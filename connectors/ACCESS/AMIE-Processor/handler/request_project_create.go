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
	"log/slog"
	"math"
	"slices"
	"strings"

	"go.opentelemetry.io/otel/codes"

	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/model"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

type RequestProjectCreateHandler struct {
	svc        *service.Service
	clusterID  string
	amieClient AmieClient
	auditSvc   AuditService
	// Packet resource names that are not catalog names, mapped to the catalog
	// resource they stand for in the custos.yaml
	resourceAliases map[string][]string
}

func NewRequestProjectCreateHandler(svc *service.Service, clusterID string, amieClient AmieClient, auditSvc AuditService, resourceAliases map[string][]string) *RequestProjectCreateHandler {
	return &RequestProjectCreateHandler{svc: svc, clusterID: clusterID, amieClient: amieClient, auditSvc: auditSvc, resourceAliases: resourceAliases}
}

func (h *RequestProjectCreateHandler) SupportsType() string { return "request_project_create" }

// Handle ensures the PI user (resolving the organization from PiOrgCode +
// PiOrganization), creates (or finds) the Project, and creates a
// ComputeAllocation populated from the packet body's ServiceUnitsAllocated,
// StartDate and EndDate.
func (h *RequestProjectCreateHandler) Handle(ctx context.Context, tx *sql.Tx, packetJSON map[string]any, packet *model.Packet, eventID string) (err error) {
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
	grantNumber := getString(body, "GrantNumber")
	if err := requireText(grantNumber, "GrantNumber"); err != nil {
		return err
	}
	piGlobalID := getString(body, "PiGlobalID")
	if err := requireText(piGlobalID, "PiGlobalID"); err != nil {
		return err
	}
	if err := requireText(getString(body, "PiEmail"), "PiEmail"); err != nil {
		return err
	}
	if h.clusterID == "" {
		return fmt.Errorf("AMIE_CLUSTER_ID not configured")
	}
	// AMIE protocol: request_project_create does not carry a ProjectID. The
	// receiving site assigns one. We use the GrantNumber as the originated_id
	// (the stable cross-site identifier on the AMIE side) so first delivery
	// and supplement/renewal re-deliveries map to the same Project row.
	//
	// TODO verify whether GrantNumber should be promoted to a first-class column on `projects`
	projectOriginatedID := grantNumber

	pi, err := h.ensurePIUser(ctx, body, piGlobalID)
	if err != nil {
		return fmt.Errorf("request_project_create: ensure PI: %w", err)
	}
	if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditCreatePerson, "user", pi.ID, "PI"); err != nil {
		return fmt.Errorf("request_project_create: audit CREATE_PERSON: %w", err)
	}

	piClusterUser, err := ensureClusterUser(ctx, h.svc, h.clusterID, pi.ID)
	if err != nil {
		return fmt.Errorf("request_project_create: ensure PI cluster user: %w", err)
	}
	if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditCreateAccount, "compute_cluster_user", piClusterUser.ID, piClusterUser.LocalUsername); err != nil {
		return fmt.Errorf("request_project_create: audit CREATE_ACCOUNT (PI): %w", err)
	}

	title := getString(body, "ProjectTitle")
	if title == "" {
		title = grantNumber
	}
	project, err := h.ensureProject(ctx, tx, projectOriginatedID, title, pi.ID)
	if err != nil {
		return fmt.Errorf("request_project_create: ensure project: %w", err)
	}
	if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditCreateProject, "project", project.ID, ""); err != nil {
		return fmt.Errorf("request_project_create: audit CREATE_PROJECT: %w", err)
	}

	resource, err := packetResource(ctx, h.svc, h.clusterID, h.resourceAliases, body)
	if err != nil {
		return fmt.Errorf("request_project_create: lookup packet resource: %w", err)
	}
	allocation, mapping, err := h.ensureAllocation(ctx, tx, body, project.ID, pi.ID, resource)
	if err != nil {
		return fmt.Errorf("request_project_create: ensure allocation: %w", err)
	}
	if mapping == nil {
		resource = nil // An extension leaves the packet resource's mapping and quotas as they are.
	}
	if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditCreateAllocation, "compute_allocation", allocation.ID, ""); err != nil {
		return fmt.Errorf("request_project_create: audit CREATE_ALLOCATION: %w", err)
	}

	if err := h.ensureResourceMappings(ctx, tx, allocation, packet, eventID, resource, mapping); err != nil {
		return fmt.Errorf("request_project_create: ensure resource mappings: %w", err)
	}

	piMembership, created, err := h.ensurePIMembership(ctx, tx, allocation, pi.ID)
	if err != nil {
		return fmt.Errorf("request_project_create: ensure PI membership: %w", err)
	}
	if err := ensureResourceQuota(ctx, tx, h.svc, piMembership, resource); err != nil {
		return fmt.Errorf("request_project_create: ensure PI resource quota: %w", err)
	}
	if err := h.svc.EnsureProjectMembership(ctx, project.ID, pi.ID, "PI"); err != nil {
		return fmt.Errorf("request_project_create: ensure PI project membership: %w", err)
	}
	if created {
		if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditCreateMembership, "compute_allocation_membership", piMembership.ID, "PI"); err != nil {
			return fmt.Errorf("request_project_create: audit CREATE_MEMBERSHIP (PI): %w", err)
		}
	}

	replyBody := map[string]any{
		"ProjectID":         project.ID,
		"GrantNumber":       grantNumber,
		"PiPersonID":        pi.ID,
		"PiRemoteSiteLogin": piClusterUser.LocalUsername,
		"ResourceList":      getStringList(body, "ResourceList"),
	}

	// NOTE - Not held for the PI's cluster account approval. This reply gives ACCESS the
	// project ID, and holding it would block the whole project there. ACCESS gets
	// the PI's login early, but the account is only created after admin approval.
	reply := map[string]any{"type": "notify_project_create", "body": replyBody}
	return sendReply(ctx, tx, h.amieClient, h.auditSvc, packet, eventID, "request_project_create", reply)
}

func (h *RequestProjectCreateHandler) ensurePIUser(ctx context.Context, body map[string]any, globalID string) (*models.User, error) {
	if u, err := h.svc.GetUserByUserIdentity(ctx, amieIdentitySource, globalID); err == nil {
		return u, nil
	} else if !errors.Is(err, service.ErrNotFound) {
		return nil, err
	}
	org, err := ensureOrganization(ctx, h.svc, getString(body, "PiOrgCode"), getString(body, "PiOrganization"))
	if err != nil {
		return nil, fmt.Errorf("ensure PI organization: %w", err)
	}
	email := getString(body, "PiEmail")
	user, err := ensureUserByEmail(ctx, h.svc, org.ID, email, getString(body, "PiFirstName"), getString(body, "PiLastName"))
	if err != nil {
		return nil, err
	}
	if _, err := h.svc.CreateUserIdentity(ctx, &models.UserIdentity{
		UserID:     user.ID,
		Source:     amieIdentitySource,
		ExternalID: globalID,
		Email:      email,
	}); err != nil {
		return nil, fmt.Errorf("create PI user identity: %w", err)
	}
	return user, nil
}

func (h *RequestProjectCreateHandler) ensureProject(ctx context.Context, tx *sql.Tx, originatedID, title, piID string) (*models.Project, error) {
	if p, err := h.svc.GetProjectByOriginatedID(ctx, originatedID); err == nil {
		// The spec says a project packet for an inactive project reactivates it.
		if p.Status != models.ProjectActive {
			return h.svc.UpdateProjectStatusTx(ctx, tx, p.ID, models.ProjectActive)
		}
		return p, nil
	} else if !errors.Is(err, service.ErrNotFound) {
		return nil, err
	}
	return h.svc.CreateProject(ctx, &models.Project{
		OriginatedID: originatedID,
		Title:        title,
		Origination:  amieIdentitySource,
		ProjectPIID:  piID,
	})
}

// ensureAllocation creates the grant's first allocation and a new one for each renewal. Any other packet changes the current allocation.
// It returns the packet resource's mapping with its new SUs, unsaved, or nil to leave it as it is.
func (h *RequestProjectCreateHandler) ensureAllocation(ctx context.Context, tx *sql.Tx, body map[string]any, projectID, piID string, resource *models.ComputeClusterResource) (*models.ComputeAllocation, *models.ComputeAllocationResourceMapping, error) {
	su, err := getNumber(body, "ServiceUnitsAllocated")
	if err != nil {
		return nil, nil, err
	}
	existing, err := h.svc.ListComputeAllocationsByProject(ctx, projectID)
	if err != nil {
		return nil, nil, fmt.Errorf("list allocations: %w", err)
	}
	renewal := strings.EqualFold(strings.TrimSpace(getString(body, "AllocationType")), "renewal")
	if len(existing) > 0 && !renewal {
		return h.changeAllocation(ctx, tx, body, currentAllocation(existing), su, resource)
	}

	// From here the packet is the project's first, or a renewal.
	start, err := getDate(body, "StartDate")
	if err != nil {
		return nil, nil, err
	}
	end, err := getDate(body, "EndDate")
	if err != nil {
		return nil, nil, err
	}
	// A renewal comes as one packet per resource. The first creates the allocation, the rest adds to it.
	if i := slices.IndexFunc(existing, func(a models.ComputeAllocation) bool { return a.StartTime.Equal(start) }); i >= 0 {
		return h.changeAllocation(ctx, tx, body, &existing[i], su, resource)
	}
	if su < 0 {
		return nil, nil, fmt.Errorf("%w: negative service units for a new allocation", model.ErrInvalidPacket)
	}

	allocation, err := h.svc.CreateComputeAllocationTx(ctx, tx, &models.ComputeAllocation{
		ProjectID:        projectID,
		ComputeClusterID: h.clusterID,
		SUAmount:         su,
		StartTime:        start,
		EndTime:          end,
	})
	mapping := &models.ComputeAllocationResourceMapping{SUAmount: new(int64(math.Round(su)))}
	if err != nil || len(existing) == 0 {
		return allocation, mapping, err
	}
	// For a renewal, the existing members of the project are added here, including the inactive ones.
	// A `reactivate` packet only flips existing memberships, so a member left out would never get the renewal.
	return allocation, mapping, h.carryMembers(ctx, tx, currentAllocation(existing).ID, allocation, piID)
}

// carryMembers gives a `renewal` the members of the previous allocation, with their status.
// Accounts belong to the project, so a renewal packet does not send them again.
func (h *RequestProjectCreateHandler) carryMembers(ctx context.Context, tx *sql.Tx, previousID string, renewal *models.ComputeAllocation, piID string) error {
	members, err := h.svc.ListComputeAllocationMembershipsForAllocation(ctx, previousID)
	if err != nil {
		return fmt.Errorf("list memberships: %w", err)
	}
	for _, m := range members {
		// The PI's membership is created with the packet's PI, right after this.
		if m.UserID == piID {
			continue
		}
		carried, err := h.svc.CreateComputeAllocationMembershipTx(ctx, tx, &models.ComputeAllocationMembership{
			ComputeAllocationID: renewal.ID,
			UserID:              m.UserID,
			StartTime:           renewal.StartTime,
			EndTime:             renewal.EndTime,
			MembershipStatus:    m.MembershipStatus,
		})
		if err != nil {
			return fmt.Errorf("carry member %s: %w", m.UserID, err)
		}
		// The member keeps the resources they were put on, uncapped for the new period.
		quotas, err := h.svc.ListQuotasForComputeAllocationMembership(ctx, m.ID)
		if err != nil {
			return fmt.Errorf("list quotas of member %s: %w", m.UserID, err)
		}
		for _, q := range quotas {
			if err := ensureResourceQuota(ctx, tx, h.svc, carried, &models.ComputeClusterResource{ID: q.ComputeClusterResourceID}); err != nil {
				return fmt.Errorf("carry quota of member %s: %w", m.UserID, err)
			}
		}
	}
	return nil
}

// ensureResourceMappings saves the packet resource's mapping. An alias of several resources or an unknown name gets none:
// the packet then grants the whole cluster, split only inside Custos.
func (h *RequestProjectCreateHandler) ensureResourceMappings(ctx context.Context, tx *sql.Tx, allocation *models.ComputeAllocation, packet *model.Packet, eventID string, resource *models.ComputeClusterResource, mapping *models.ComputeAllocationResourceMapping) error {
	if resource == nil {
		return nil
	}
	if mapping.ID != "" {
		_, err := h.svc.UpdateAllocationResourceMappingTx(ctx, tx, allocation.ID, resource.ID, mapping.SUAmount)
		return err
	}
	return h.attachResource(ctx, tx, allocation, packet, eventID, resource, mapping.SUAmount)
}

// packetResource returns the one catalog resource a packet's SUs belong to, or nil when they cover several, as with an
// alias of several, or none.
func packetResource(ctx context.Context, svc *service.Service, clusterID string, resourceAliases map[string][]string, body map[string]any) (*models.ComputeClusterResource, error) {
	packetNames := getStringList(body, "ResourceList")
	if len(packetNames) != 1 {
		return nil, nil
	}
	// One packet resource can stand for several catalog resources, such as two GPU partitions with their own rates.
	names, ok := resourceAliases[packetNames[0]]
	if !ok {
		names = packetNames
	}
	if len(names) != 1 {
		return nil, nil
	}
	resource, err := svc.GetComputeClusterResourceByNameAndCluster(ctx, names[0], clusterID)
	if errors.Is(err, service.ErrNotFound) {
		slog.WarnContext(ctx, "amie: packet resource not in the cluster catalog, mapping skipped",
			"resource", names[0])
		return nil, nil
	}
	return resource, err
}

func (h *RequestProjectCreateHandler) attachResource(ctx context.Context, tx *sql.Tx, allocation *models.ComputeAllocation, packet *model.Packet, eventID string, resource *models.ComputeClusterResource, sus *int64) error {
	mapping, err := h.svc.AttachResourceToAllocationTx(ctx, tx, allocation.ID, resource.ID, sus)
	if err != nil {
		return fmt.Errorf("attach resource %q: %w", resource.Name, err)
	}
	if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditAttachResource, "compute_allocation_resource_mapping", mapping.ID, resource.Name); err != nil {
		return fmt.Errorf("audit ATTACH_RESOURCE: %w", err)
	}
	return nil
}

// ensurePIMembership asserts the PI as a role=PI membership on the allocation.
// Returns (membership, created=true) when it inserted a new row, or
// (existing, created=false) on redelivery. The service rejects a second
// distinct PI on the same allocation.
func (h *RequestProjectCreateHandler) ensurePIMembership(ctx context.Context, tx *sql.Tx, allocation *models.ComputeAllocation, piID string) (*models.ComputeAllocationMembership, bool, error) {
	existing, err := h.svc.ListComputeAllocationMembershipsForAllocation(ctx, allocation.ID)
	if err != nil {
		return nil, false, fmt.Errorf("list memberships: %w", err)
	}
	for _, m := range existing {
		if m.UserID == piID {
			active, err := reactivate(ctx, tx, h.svc, m.ComputeAllocationMembership)
			return active, false, err
		}
	}
	created, err := h.svc.CreateComputeAllocationMembershipTx(ctx, tx, &models.ComputeAllocationMembership{
		ComputeAllocationID: allocation.ID,
		UserID:              piID,
		StartTime:           allocation.StartTime,
		EndTime:             allocation.EndTime,
		MembershipStatus:    models.ComputeAllocationMembershipActive,
	})
	if err != nil {
		return nil, false, err
	}
	return created, true, nil
}

// changeAllocation applies a repeat packet by its AllocationType, to the packet resource's SUs too, and keeps a
// diff row as history. See "Allocation types" in ../README.md.
func (h *RequestProjectCreateHandler) changeAllocation(ctx context.Context, tx *sql.Tx, body map[string]any, alloc *models.ComputeAllocation, su float64, resource *models.ComputeClusterResource) (*models.ComputeAllocation, *models.ComputeAllocationResourceMapping, error) {
	mapping := &models.ComputeAllocationResourceMapping{}
	if resource != nil {
		mappings, err := h.svc.ListResourceMappingsForAllocation(ctx, alloc.ID)
		if err != nil {
			return nil, nil, fmt.Errorf("list resource mappings: %w", err)
		}
		for _, m := range mappings {
			if m.ComputeClusterResourceID == resource.ID {
				mapping = &m
			}
		}
	}
	diffType := strings.ToUpper(strings.TrimSpace(getString(body, "AllocationType")))
	if diffType == "" {
		diffType = "GRANT"
	}
	if diffType == "EXTENSION" {
		end, err := getDate(body, "EndDate")
		if err != nil {
			return nil, nil, err
		}
		alloc.EndTime = end
		resource = nil
	} else {
		// Every other type adds the amount. It is signed, so a negative transfer deducts.
		alloc.SUAmount += su
		// An uncapped mapping, from before resources were split, stays uncapped: its share is unknown.
		switch {
		case mapping.SUAmount != nil:
			mapping.SUAmount = new(max(0, int64(math.Round(float64(*mapping.SUAmount)+su))))
		case mapping.ID == "":
			mapping.SUAmount = new(max(0, int64(math.Round(su))))
		}
	}
	alloc.Status = models.ComputeAllocationActive
	if err := h.svc.UpdateComputeAllocationTx(ctx, tx, alloc); err != nil {
		return nil, nil, fmt.Errorf("change allocation: %w", err)
	}
	if _, err := h.svc.CreateComputeAllocationDiffTx(ctx, tx, &models.ComputeAllocationDiff{
		ComputeAllocationID: alloc.ID,
		DiffType:            diffType,
		NewSUAmount:         su,
		Status:              models.ComputeAllocationActive,
		Description:         fmt.Sprintf("AMIE %s of %g SUs", diffType, su),
	}); err != nil {
		return nil, nil, fmt.Errorf("record allocation diff: %w", err)
	}
	if resource == nil {
		return alloc, nil, nil
	}
	return alloc, mapping, nil
}
