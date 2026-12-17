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
	"time"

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
// PiOrganization), creates (or finds) the Project and its ComputeAllocation,
// and applies the packet's ServiceUnitsAllocated, StartDate and EndDate to the
// packet resources' mappings, from which the allocation's SUs and dates follow.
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

	allocationType := strings.ToUpper(strings.TrimSpace(getString(body, "AllocationType")))
	if allocationType == "" {
		allocationType = "GRANT"
	}
	allocation, err := h.ensureAllocation(ctx, tx, body, project.ID, grantNumber)
	if err != nil {
		return fmt.Errorf("request_project_create: ensure allocation: %w", err)
	}
	if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditCreateAllocation, "compute_allocation", allocation.ID, ""); err != nil {
		return fmt.Errorf("request_project_create: audit CREATE_ALLOCATION: %w", err)
	}

	start, end, err := packetPeriod(body, allocationType, allocation)
	if err != nil {
		return fmt.Errorf("request_project_create: %w", err)
	}
	if err := h.ensureResourceMappings(ctx, tx, body, allocationType, allocation, start, end, packet, eventID); err != nil {
		return fmt.Errorf("request_project_create: ensure resource mappings: %w", err)
	}
	if allocationType == "RENEWAL" {
		if err := h.extendMemberships(ctx, tx, allocation, end); err != nil {
			return fmt.Errorf("request_project_create: extend memberships: %w", err)
		}
	}

	piMembership, created, err := h.ensurePIMembership(ctx, tx, allocation, pi.ID, start, end)
	if err != nil {
		return fmt.Errorf("request_project_create: ensure PI membership: %w", err)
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

// ensureAllocation also changes the allocation when the project already has one.
func (h *RequestProjectCreateHandler) ensureAllocation(ctx context.Context, tx *sql.Tx, body map[string]any, projectID, grantNumber string) (*models.ComputeAllocation, error) {
	su, err := getNumber(body, "ServiceUnitsAllocated")
	if err != nil {
		return nil, err
	}
	existing, err := h.svc.ListComputeAllocationsByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list allocations: %w", err)
	}
	if len(existing) > 0 {
		// A grant has one allocation, active or not. This handler never makes a second.
		return h.changeAllocation(ctx, tx, &existing[0])
	}
	if su < 0 {
		return nil, fmt.Errorf("%w: negative service units for a project with no allocation", model.ErrInvalidPacket)
	}

	return h.svc.CreateComputeAllocationTx(ctx, tx, &models.ComputeAllocation{
		ProjectID:        projectID,
		Name:             grantNumber,
		ComputeClusterID: h.clusterID,
	})
}

// packetPeriod is the packet's StartDate and EndDate, each defaulting to the allocation's current period. A renewal needs
// both, and an extension its EndDate.
func packetPeriod(body map[string]any, allocationType string, alloc *models.ComputeAllocation) (start, end time.Time, err error) {
	if alloc.StartTime != nil { // Set together with EndTime.
		start, end = *alloc.StartTime, *alloc.EndTime
	}
	if d, err := getDate(body, "StartDate"); err == nil {
		start = d
	} else if allocationType == "RENEWAL" {
		return start, end, err
	}
	if d, err := getDate(body, "EndDate"); err == nil {
		end = d
	} else if allocationType == "RENEWAL" || allocationType == "EXTENSION" {
		return start, end, err
	}
	return start, end, nil
}

// ensureResourceMappings applies the packet to its resources' mappings, splitting its SUs evenly over the resources
// found in the catalog. See "Allocation types" in ../README.md.
func (h *RequestProjectCreateHandler) ensureResourceMappings(ctx context.Context, tx *sql.Tx, body map[string]any, allocationType string, allocation *models.ComputeAllocation, start, end time.Time, packet *model.Packet, eventID string) error {
	var catalogNames []string
	var resources []*models.ComputeClusterResource
	for _, packetName := range getStringList(body, "ResourceList") {
		// One packet resource can stand for several catalog resources, such as two GPU partitions with their own rates.
		names, ok := h.resourceAliases[packetName]
		if !ok {
			names = []string{packetName}
		}
		for _, name := range names {
			if slices.Contains(catalogNames, name) {
				continue
			}
			catalogNames = append(catalogNames, name)
			resource, err := h.svc.GetComputeClusterResourceByNameAndCluster(ctx, name, h.clusterID)
			if errors.Is(err, service.ErrNotFound) {
				slog.WarnContext(ctx, "amie: packet resource not in the cluster catalog, mapping skipped",
					"resource", name, "allocation_id", allocation.ID)
				continue
			}
			if err != nil {
				return fmt.Errorf("lookup resource %q: %w", name, err)
			}
			resources = append(resources, resource)
		}
	}
	if len(resources) == 0 {
		return fmt.Errorf("packet resources %v are not in the cluster catalog, so its SUs have no mapping", catalogNames)
	}

	su, _ := getNumber(body, "ServiceUnitsAllocated") // Checked by ensureAllocation.
	total := int64(math.Round(su))
	if allocationType == "EXTENSION" {
		total = 0 // An extension moves dates only.
	}
	for i, resource := range resources {
		share := total*int64(i+1)/int64(len(resources)) - total*int64(i)/int64(len(resources))
		var current *models.ComputeAllocationResourceMapping
		var err error
		if allocationType == "RENEWAL" {
			// A renewal's mapping is the one starting on its StartDate; earlier ones stay.
			list, err := h.svc.ListResourceMappingsForPairTx(ctx, tx, allocation.ID, resource.ID)
			if err != nil {
				return fmt.Errorf("list resource %q mappings: %w", resource.Name, err)
			}
			for _, m := range list {
				if m.StartTime.Equal(start) {
					current = &m
				}
			}
		} else if current, err = h.svc.GetCurrentResourceMappingTx(ctx, tx, allocation.ID, resource.ID); err != nil {
			return fmt.Errorf("lookup resource %q mapping: %w", resource.Name, err)
		}
		if current == nil && allocationType == "EXTENSION" {
			continue // No mapping to extend.
		}
		if current == nil {
			created, err := h.svc.AttachResourceToAllocationTx(ctx, tx, allocation.ID, resource.ID, max(share, 0), start, end, allocationType)
			if err != nil {
				return fmt.Errorf("attach resource %q: %w", resource.Name, err)
			}
			if err := h.auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditAttachResource, "compute_allocation_resource_mapping", created.ID, resource.Name); err != nil {
				return fmt.Errorf("audit ATTACH_RESOURCE: %w", err)
			}
			continue
		}
		next := *current
		switch allocationType {
		case "RENEWAL":
			next.SUAmount, next.EndTime = max(share, 0), end
		case "EXTENSION":
			next.EndTime = end
		default:
			next.SUAmount = max(current.SUAmount+share, 0)
		}
		if next.SUAmount == current.SUAmount && next.EndTime.Equal(current.EndTime) {
			continue
		}
		if _, err := h.svc.UpdateAllocationResourceMappingTx(ctx, tx, current, &next, allocationType); err != nil {
			return fmt.Errorf("change resource %q: %w", resource.Name, err)
		}
		if allocationType == "EXTENSION" {
			if err := h.extendMemberships(ctx, tx, allocation, end); err != nil {
				return fmt.Errorf("extend memberships: %w", err)
			}
		}
	}
	return nil
}

// extendMemberships moves the allocation's active, dated memberships to end at a renewal's or extension's end, so
// members keep access through it.
func (h *RequestProjectCreateHandler) extendMemberships(ctx context.Context, tx *sql.Tx, allocation *models.ComputeAllocation, end time.Time) error {
	memberships, err := h.svc.ListComputeAllocationMembershipsForAllocation(ctx, allocation.ID)
	if err != nil {
		return fmt.Errorf("list memberships: %w", err)
	}
	for _, m := range memberships {
		if m.MembershipStatus != models.ComputeAllocationMembershipActive || m.EndTime.IsZero() || !m.EndTime.Before(end) {
			continue
		}
		next := m.ComputeAllocationMembership
		next.EndTime = end
		if _, err := h.svc.UpdateComputeAllocationMembershipTx(ctx, tx, &next); err != nil {
			return fmt.Errorf("extend membership %q: %w", m.ID, err)
		}
	}
	return nil
}

// ensurePIMembership asserts the PI as a role=PI membership on the allocation, for start to end when new.
// Returns (membership, created=true) when it inserted a new row, or
// (existing, created=false) on redelivery. The service rejects a second
// distinct PI on the same allocation.
func (h *RequestProjectCreateHandler) ensurePIMembership(ctx context.Context, tx *sql.Tx, allocation *models.ComputeAllocation, piID string, start, end time.Time) (*models.ComputeAllocationMembership, bool, error) {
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
		StartTime:           start,
		EndTime:             end,
		MembershipStatus:    models.ComputeAllocationMembershipActive,
	})
	if err != nil {
		return nil, false, err
	}
	return created, true, nil
}

// changeAllocation reactivates the allocation for a repeat packet. The packet's
// SUs and dates go to the mappings.
func (h *RequestProjectCreateHandler) changeAllocation(ctx context.Context, tx *sql.Tx, alloc *models.ComputeAllocation) (*models.ComputeAllocation, error) {
	alloc.Status = models.ComputeAllocationActive
	if err := h.svc.UpdateComputeAllocationTx(ctx, tx, alloc); err != nil {
		return nil, fmt.Errorf("change allocation: %w", err)
	}
	return alloc, nil
}
