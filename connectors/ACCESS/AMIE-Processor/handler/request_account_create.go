// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License.  You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied.  See the License for the
// specific language governing permissions and limitations
// under the License.

package handler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"slices"

	"go.opentelemetry.io/otel/codes"

	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/model"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

type RequestAccountCreateHandler struct {
	svc        *service.Service
	clusterID  string
	amieClient AmieClient
	auditSvc   AuditService
	// Packet resource names that are not catalog names, mapped to the catalog resources they stand for.
	resourceAliases map[string][]string
}

func NewRequestAccountCreateHandler(svc *service.Service, clusterID string, amieClient AmieClient, auditSvc AuditService, resourceAliases map[string][]string) *RequestAccountCreateHandler {
	return &RequestAccountCreateHandler{svc: svc, clusterID: clusterID, amieClient: amieClient, auditSvc: auditSvc, resourceAliases: resourceAliases}
}

func (h *RequestAccountCreateHandler) SupportsType() string { return "request_account_create" }

// Handle ensures the User (with UserIdentity), looks up the Project (which
// must already exist from a prior request_project_create), provisions a
// ComputeClusterUser on the configured cluster, and attaches a
// ComputeAllocationMembership against the project's allocation. Replies with
// the assigned posix username.
func (h *RequestAccountCreateHandler) Handle(ctx context.Context, tx *sql.Tx, packetJSON map[string]any, packet *model.Packet, eventID string) (err error) {
	ctx, span := tracing.Start(ctx, "amie.handle:"+packet.Type)
	defer span.End()
	defer func() {
		if err != nil {
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
		}
	}()

	body, err := getBody(packetJSON)
	if err != nil {
		return err
	}
	projectID := getString(body, "ProjectID")
	if err := requireText(projectID, "ProjectID"); err != nil {
		return err
	}
	if err := requireText(getString(body, "GrantNumber"), "GrantNumber"); err != nil {
		return err
	}
	userGlobalID := getString(body, "UserGlobalID")
	if err := requireText(userGlobalID, "UserGlobalID"); err != nil {
		return err
	}
	if err := requireText(getString(body, "UserEmail"), "UserEmail"); err != nil {
		return err
	}
	if h.clusterID == "" {
		return fmt.Errorf("AMIE_CLUSTER_ID not configured")
	}

	user, err := h.ensureUser(ctx, body, userGlobalID)
	if err != nil {
		return fmt.Errorf("request_account_create: ensure user: %w", err)
	}
	if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditCreatePerson, "user", user.ID, ""); err != nil {
		return fmt.Errorf("request_account_create: audit CREATE_PERSON: %w", err)
	}

	// AMIE replies to notify_project_create with project.id (Custos UUID), so
	// subsequent packets carry that id back to us as body.ProjectID.
	project, err := h.svc.GetProject(ctx, projectID)
	if err != nil {
		return fmt.Errorf("request_account_create: project %q not found (request_project_create must precede this packet): %w", projectID, err)
	}
	if user.ID == project.ProjectPIID {
		if err := h.amieClient.ReplyToPacket(ctx, packet.AmieID, model.TransactionFailureReply("user is already the project PI")); err != nil {
			return fmt.Errorf("request_account_create: sending failure reply: %w", err)
		}
		packet.Status = model.PacketStatusRefused
		return h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditReplySent, "reply", "", string(packet.Status))
	}

	allocations, err := h.svc.ListComputeAllocationsByProject(ctx, project.ID)
	if err != nil {
		return fmt.Errorf("request_account_create: list allocations: %w", err)
	}
	if len(allocations) == 0 {
		return fmt.Errorf("request_account_create: project %q has no ComputeAllocation; request_project_create did not provision one", projectID)
	}
	// The account belongs to the project, so the member joins every allocation that has not ended, a renewal that has not started included.
	joins := slices.DeleteFunc(slices.Clone(allocations), func(a models.ComputeAllocation) bool { return a.Status == models.ComputeAllocationEnded })
	if len(joins) == 0 {
		joins = []models.ComputeAllocation{*currentAllocation(allocations)}
	}

	account, err := ensureClusterUser(ctx, h.svc, h.clusterID, user.ID)
	if err != nil {
		return fmt.Errorf("request_account_create: ensure compute cluster user: %w", err)
	}
	if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditCreateAccount, "compute_cluster_user", account.ID, account.LocalUsername); err != nil {
		return fmt.Errorf("request_account_create: audit CREATE_ACCOUNT: %w", err)
	}

	resource, err := packetResource(ctx, h.svc, h.clusterID, h.resourceAliases, body)
	if err != nil {
		return fmt.Errorf("request_account_create: lookup packet resource: %w", err)
	}
	role := normalizeRole(getString(body, "UserRole"))
	for _, allocation := range joins {
		membership, created, err := h.ensureMembership(ctx, tx, &allocation, user.ID)
		if err != nil {
			return fmt.Errorf("request_account_create: ensure membership: %w", err)
		}
		if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditCreateMembership, "compute_allocation_membership", membership.ID,
			fmt.Sprintf("allocation=%s user=%s role=%s", allocation.ID, user.ID, role)); err != nil {
			return fmt.Errorf("request_account_create: audit CREATE_MEMBERSHIP: %w", err)
		}
		if err := ensureResourceQuota(ctx, tx, h.svc, membership, created, resource); err != nil {
			return fmt.Errorf("request_account_create: ensure resource quota: %w", err)
		}
	}
	if err := h.svc.EnsureProjectMembership(ctx, project.ID, user.ID, role); err != nil {
		return fmt.Errorf("request_account_create: ensure project membership: %w", err)
	}

	replyBody := map[string]any{
		"ProjectID":           projectID,
		"GrantNumber":         getString(body, "GrantNumber"),
		"UserPersonID":        user.ID,
		"UserRemoteSiteLogin": account.LocalUsername,
		"ResourceList":        getStringList(body, "ResourceList"),
	}
	if v := getString(body, "UserOrgCode"); v != "" {
		replyBody["UserOrgCode"] = v
	}
	reply := map[string]any{"type": "notify_account_create", "body": replyBody}
	if err := replyWhenAccountApproved(ctx, tx, h.amieClient, h.auditSvc, packet, eventID, account, reply); err != nil {
		return fmt.Errorf("request_account_create: %w", err)
	}
	return nil
}

func (h *RequestAccountCreateHandler) ensureUser(ctx context.Context, body map[string]any, globalID string) (*models.User, error) {
	if u, err := h.svc.GetUserByUserIdentity(ctx, amieIdentitySource, globalID); err == nil {
		return u, nil
	} else if !errors.Is(err, service.ErrNotFound) {
		return nil, err
	}

	org, err := ensureOrganization(ctx, h.svc, getString(body, "UserOrgCode"), getString(body, "UserOrganization"))
	if err != nil {
		return nil, fmt.Errorf("ensure user organization: %w", err)
	}
	email := getString(body, "UserEmail")
	user, err := ensureUserByEmail(ctx, h.svc, org.ID, email, getString(body, "UserFirstName"), getString(body, "UserLastName"))
	if err != nil {
		return nil, err
	}
	if _, err := h.svc.CreateUserIdentity(ctx, &models.UserIdentity{
		UserID:     user.ID,
		Source:     amieIdentitySource,
		ExternalID: globalID,
		Email:      email,
	}); err != nil {
		return nil, fmt.Errorf("create user identity: %w", err)
	}
	return user, nil
}

// ensureMembership reactivates a known member unless the allocation is turned off.
// On an inactive project the member stays inactive, as the spec says.
func (h *RequestAccountCreateHandler) ensureMembership(ctx context.Context, tx *sql.Tx, allocation *models.ComputeAllocation, userID string) (m *models.ComputeAllocationMembership, created bool, err error) {
	existing, err := h.svc.ListComputeAllocationMembershipsForAllocation(ctx, allocation.ID)
	if err != nil {
		return nil, false, fmt.Errorf("list memberships: %w", err)
	}
	for _, m := range existing {
		if m.UserID == userID {
			if allocation.Status == models.ComputeAllocationInactive {
				return &m.ComputeAllocationMembership, false, nil
			}
			active, err := reactivate(ctx, tx, h.svc, m.ComputeAllocationMembership)
			return active, false, err
		}
	}
	m, err = h.svc.CreateComputeAllocationMembershipTx(ctx, tx, &models.ComputeAllocationMembership{
		ComputeAllocationID: allocation.ID,
		UserID:              userID,
		StartTime:           allocation.StartTime,
		EndTime:             allocation.EndTime,
	})
	return m, true, err
}
