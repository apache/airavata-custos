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
	"strconv"
	"strings"
	"time"

	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/model"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

type PacketHandler interface {
	Handle(ctx context.Context, tx *sql.Tx, packetJSON map[string]any, packet *model.Packet, eventID string) error
	SupportsType() string
}

// AmieClient sends replies back to the AMIE server.
type AmieClient interface {
	ReplyToPacket(ctx context.Context, packetRecID int64, reply map[string]any) error
}

// AuditService writes one audit_events row (source='amie') plus the matching
// amie_audit_extras row carrying (packet_id, event_id).
type AuditService interface {
	Log(ctx context.Context, tx *sql.Tx, packetID, eventID string, action model.AuditAction, entityType, entityID, summary string) error
}

const amieIdentitySource = "access"

const allocationStatusChangeDiff = "ALLOCATION_STATUS_CHANGE"

func requireText(val, fieldName string) error {
	if strings.TrimSpace(val) == "" {
		return fmt.Errorf("%w: '%s' must not be empty", model.ErrInvalidPacket, fieldName)
	}
	return nil
}

func getString(m map[string]any, key string) string {
	if v, ok := m[key]; ok {
		if s, ok := v.(string); ok {
			return s
		}
	}
	return ""
}

func getBody(packetJSON map[string]any) (map[string]any, error) {
	b, ok := packetJSON["body"]
	if !ok {
		return nil, fmt.Errorf("packet missing 'body'")
	}
	body, ok := b.(map[string]any)
	if !ok {
		return nil, fmt.Errorf("packet 'body' is not an object")
	}
	return body, nil
}

var roleNormalizer = strings.NewReplacer(" ", "", "-", "", "_", "")

func normalizeRole(raw string) string {
	switch strings.ToUpper(roleNormalizer.Replace(raw)) {
	case "PI":
		return "PI"
	case "COPI":
		return "CO_PI"
	case "ALLOCATIONMANAGER":
		return "ALLOCATION_MANAGER"
	default:
		return "MEMBER"
	}
}

func getStringList(body map[string]any, key string) []string {
	v, ok := body[key]
	if !ok {
		return nil
	}
	arr, ok := v.([]any)
	if !ok {
		return nil
	}
	var result []string
	for _, item := range arr {
		if s, ok := item.(string); ok {
			result = append(result, s)
		}
	}
	return result
}

// resolvePerson finds a user by PersonID (the Custos user id sent in
// notify_account_create and notify_project_create), else by GlobalID.
// A merged user counts as not found; its identities moved to the survivor.
func resolvePerson(ctx context.Context, svc *service.Service, personID, globalID string) (*models.User, error) {
	user, err := svc.GetUser(ctx, personID)
	merged := err == nil && user.Status == models.UserMerged
	if (merged || errors.Is(err, service.ErrNotFound)) && globalID != "" {
		user, err = svc.GetUserByUserIdentity(ctx, amieIdentitySource, globalID)
	}
	if err == nil && user.Status == models.UserMerged {
		return nil, service.ErrNotFound
	}
	return user, err
}

// ensureUserIdentity is the idempotent upsert used by data_project_create
// and data_account_create. It is a no-op when the user already has an AMIE
// UserIdentity row for this globalID; creates one otherwise. Pre-existing
// rows are NOT touched here, attribute updates (org / orgCode / nsfStatus)
// are owned by request_user_modify.
func ensureUserIdentity(ctx context.Context, svc *service.Service, userID, globalID string) error {
	if globalID == "" {
		return nil
	}
	if existing, err := svc.GetUserIdentityBySourceAndExternalID(ctx, amieIdentitySource, globalID); err == nil {
		if existing.UserID == userID {
			return nil
		}
		return fmt.Errorf("user identity for %s=%s is bound to user %s (not %s)", amieIdentitySource, globalID, existing.UserID, userID)
	} else if !errors.Is(err, service.ErrNotFound) {
		return err
	}
	if _, err := svc.CreateUserIdentity(ctx, &models.UserIdentity{
		UserID:     userID,
		Source:     amieIdentitySource,
		ExternalID: globalID,
	}); err != nil {
		return fmt.Errorf("create user identity: %w", err)
	}
	return nil
}

// currentAllocation returns the active allocation, else the latest that has started, else the latest.
// A renewal can arrive before its start date, and until then packets apply to the earlier allocation.
func currentAllocation(allocations []models.ComputeAllocation) *models.ComputeAllocation {
	if i := slices.IndexFunc(allocations, func(a models.ComputeAllocation) bool { return a.Status == models.ComputeAllocationActive }); i >= 0 {
		return &allocations[i]
	}
	now := time.Now()
	started := slices.DeleteFunc(slices.Clone(allocations), func(a models.ComputeAllocation) bool { return a.StartTime.After(now) })
	if len(started) == 0 {
		started = allocations
	}
	current := slices.MaxFunc(started, func(a, b models.ComputeAllocation) int { return a.StartTime.Compare(b.StartTime) })
	return &current
}

// reactivate sets an existing membership back to active. The spec says a
// create packet for a known account also reactivates it.
func reactivate(ctx context.Context, tx *sql.Tx, svc *service.Service, m models.ComputeAllocationMembership) (*models.ComputeAllocationMembership, error) {
	if m.MembershipStatus == models.ComputeAllocationMembershipActive {
		return &m, nil
	}
	return svc.UpdateComputeAllocationMembershipStatusTx(ctx, tx, m.ID, models.ComputeAllocationMembershipActive)
}

// flipUserMemberships flips every ComputeAllocationMembership the user holds
// under any allocation belonging to the given project (Custos project.id) to
// the given status. Returns the rows that were updated. Silently returns an
// empty slice when the project or user is unknown, the reply still goes back
// to AMIE but no state changes.
func flipUserMemberships(ctx context.Context, tx *sql.Tx, svc *service.Service, projectID, userID string, status models.ComputeAllocationMembershipStatus) ([]models.ComputeAllocationMembership, error) {
	project, err := svc.GetProject(ctx, projectID)
	if err != nil {
		if errors.Is(err, service.ErrNotFound) {
			return nil, nil
		}
		return nil, fmt.Errorf("lookup project: %w", err)
	}
	allocations, err := svc.ListComputeAllocationsByProject(ctx, project.ID)
	if err != nil {
		return nil, fmt.Errorf("list allocations: %w", err)
	}
	var updated []models.ComputeAllocationMembership
	for _, a := range allocations {
		members, err := svc.ListComputeAllocationMembershipsForAllocation(ctx, a.ID)
		if err != nil {
			return nil, fmt.Errorf("list memberships for allocation %s: %w", a.ID, err)
		}
		for _, m := range members {
			if m.UserID != userID {
				continue
			}
			flipped, err := svc.UpdateComputeAllocationMembershipStatusTx(ctx, tx, m.ID, status)
			if err != nil {
				return nil, fmt.Errorf("update membership %s: %w", m.ID, err)
			}
			updated = append(updated, *flipped)
		}
	}
	return updated, nil
}

func sendReply(ctx context.Context, tx *sql.Tx, client AmieClient, auditSvc AuditService, packet *model.Packet, eventID, errPrefix string, reply map[string]any) error {
	if err := client.ReplyToPacket(ctx, packet.AmieID, reply); err != nil {
		return fmt.Errorf("%s: sending reply: %w", errPrefix, err)
	}
	if err := auditSvc.Log(ctx, tx, packet.ID, eventID, model.AuditReplySent, "reply", "", ""); err != nil {
		return fmt.Errorf("%s: audit REPLY_SENT: %w", errPrefix, err)
	}
	return nil
}

func transactionSuccessReply(message string) map[string]any {
	return map[string]any{
		"type": "inform_transaction_complete",
		"body": map[string]any{
			"StatusCode": "Success",
			"DetailCode": float64(1),
			"Message":    message,
		},
	}
}

// ensureClusterUser returns the user's existing cluster mapping or
// provisions a new one via the POSIX allocator.
func ensureClusterUser(ctx context.Context, svc *service.Service, clusterID, userID string) (*models.ComputeClusterUser, error) {
	existing, err := svc.ListComputeClusterUsersByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list compute cluster users: %w", err)
	}
	for _, a := range existing {
		if a.ComputeClusterID == clusterID {
			return &a, nil
		}
	}
	return allocateAndCreateClusterUser(ctx, svc, clusterID, userID)
}

// ensureUserByEmail returns the user with email, creating a PENDING one if none exists.
// An existing user, added internally, takes the organization and name from ACCESS.
func ensureUserByEmail(ctx context.Context, svc *service.Service, orgID, email, first, last string) (*models.User, error) {
	user, err := svc.GetUserByEmail(ctx, email)
	switch {
	case err == nil:
		user.OrganizationID, user.FirstName, user.LastName = orgID, first, last
		if err := svc.UpdateUser(ctx, user); err != nil {
			return nil, fmt.Errorf("update user: %w", err)
		}
		return user, nil
	case errors.Is(err, service.ErrNotFound):
		user, err = svc.CreateUser(ctx, &models.User{
			OrganizationID: orgID,
			FirstName:      first,
			LastName:       last,
			Email:          email,
			Status:         models.UserPending,
		})
		if err != nil {
			return nil, fmt.Errorf("create user: %w", err)
		}
		return user, nil
	default:
		return nil, err
	}
}

// ensureOrganization looks up an Organization by its originated_id (the
// AMIE-side org code such as "TEST123"); creates one if missing, using the
// human-readable organization name from the packet.
func ensureOrganization(ctx context.Context, svc *service.Service, code, name string) (*models.Organization, error) {
	if code == "" {
		return nil, fmt.Errorf("organization code is empty")
	}
	if org, err := svc.GetOrganizationByOriginatedID(ctx, code); err == nil {
		return org, nil
	} else if !errors.Is(err, service.ErrNotFound) {
		return nil, err
	}
	if name == "" {
		name = code
	}
	return svc.CreateOrganization(ctx, &models.Organization{
		OriginatedID: code,
		Name:         name,
	})
}

// getNumber reads a number from a packet body field. AMIE sends numbers like
// ServiceUnitsAllocated as JSON strings, with a decimal point ("1000.0").
func getNumber(body map[string]any, key string) (float64, error) {
	raw := getString(body, key)
	if raw == "" {
		return 0, fmt.Errorf("'%s' is empty", key)
	}
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return 0, fmt.Errorf("'%s' is not a number: %w", key, err)
	}
	// ParseFloat accepts "NaN" and "Inf", which would break every later sum.
	if math.IsNaN(f) || math.IsInf(f, 0) {
		return 0, fmt.Errorf("%w: '%s' is not a finite number", model.ErrInvalidPacket, key)
	}
	return f, nil
}

// getDate reads a YYYY-MM-DD string from a packet body field. Returns the
// parsed time in UTC.
func getDate(body map[string]any, key string) (time.Time, error) {
	raw := getString(body, key)
	if raw == "" {
		return time.Time{}, fmt.Errorf("'%s' is empty", key)
	}
	t, err := time.Parse("2006-01-02", raw)
	if err != nil {
		return time.Time{}, fmt.Errorf("'%s' is not a YYYY-MM-DD date: %w", key, err)
	}
	return t, nil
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

// ensureResourceQuota puts a member added on the packet resource on it, with no cap, out of the allocation's pool.
// A member from before without quotas draws on the pool, and stays there.
func ensureResourceQuota(ctx context.Context, tx *sql.Tx, svc *service.Service, membership *models.ComputeAllocationMembership, created bool, resource *models.ComputeClusterResource) error {
	if resource == nil {
		return nil
	}
	if !created {
		if quotas, err := svc.ListQuotasForComputeAllocationMembership(ctx, membership.ID); err != nil || len(quotas) == 0 {
			return err
		}
	}
	_, err := svc.CreateComputeAllocationMembershipResourceQuotaTx(ctx, tx, &models.ComputeAllocationMembershipResourceQuota{
		ComputeAllocationMembershipID: membership.ID,
		ComputeClusterResourceID:      resource.ID,
	})
	if errors.Is(err, service.ErrAlreadyExists) {
		return nil
	}
	return err
}
