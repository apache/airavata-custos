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

// Package qos keeps the SLURM QoS of each cluster and the QoS each allocation
// and member is granted. A change is published as an event, which the
// association subscriber applies to SLURM.
package qos

import (
	"context"
	"database/sql"
	"fmt"
	"regexp"
	"slices"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/internal/db"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// Events this connector publishes for itself. The grant events carry the
// allocation or membership whose associations need rewriting.
const (
	CreateEvent          events.EventType = "slurm_qos::create"
	UpdateEvent          events.EventType = "slurm_qos::update"
	DeleteEvent          events.EventType = "slurm_qos::delete"
	AllocationGrantEvent events.EventType = "slurm_allocation_qos::update"
	MembershipGrantEvent events.EventType = "slurm_membership_qos::update"
)

// QoS is a SLURM QoS on a cluster. Names are unique across clusters, as SLURM keys a QoS by name.
type QoS struct {
	ID                   string          `json:"id"                 db:"id"`
	ComputeClusterID     string          `json:"compute_cluster_id" db:"compute_cluster_id"`
	Name                 string          `json:"name"               db:"name"`
	Description          string          `json:"description"        db:"description"`
	Priority             int64           `json:"priority"           db:"priority"`
	MaxWallMinutesPerJob *int64          `json:"max_wall_minutes_per_job" db:"max_wall_minutes_per_job"`
	MaxJobsPerUser       *int64          `json:"max_jobs_per_user"  db:"max_jobs_per_user"`
	ResourceLimits       []ResourceLimit `json:"resource_limits"    db:"resource_limits"`
	AllocationCount      int64           `json:"allocation_count"   db:"allocation_count"` // Allocations granting it, directly or through a member; read-only.
}

// ResourceLimit caps one TRES on a QoS. A nil count sets no limit.
type ResourceLimit struct {
	models.ResourceLimit        // GrpTRES, GrpTRESMins and MaxTRESPerJob
	MaxPerUser           *int64 `json:"max_per_user"` // MaxTRESPerUser
}

// Grants is the QoS an allocation grants, with the members that have their own.
type Grants struct {
	QoS     []string            `json:"qos"`     // The allocation's; the first is the default.
	Members map[string][]string `json:"members"` // By membership ID; a member left out inherits the allocation's.
}

// Service manages QoS and their grants.
type Service struct {
	db    *sqlx.DB
	bus   *events.Bus
	core  service.CoreService
	store *store
}

func NewService(database *sqlx.DB, bus *events.Bus, core service.CoreService) *Service {
	return &Service{db: database, bus: bus, core: core, store: &store{db: database}}
}

// SLURM lowercases QoS names, so only lowercase names round-trip.
var qosName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]*$`)

// ListQoS returns the cluster's QoS with their allocation counts, ordered by name.
func (s *Service) ListQoS(ctx context.Context, clusterID string) ([]QoS, error) {
	if _, err := s.core.GetComputeCluster(ctx, clusterID); err != nil {
		return nil, err
	}
	return s.store.findByCluster(ctx, clusterID)
}

// CreateQoS adds a QoS to an existing cluster.
func (s *Service) CreateQoS(ctx context.Context, q *QoS) (*QoS, error) {
	if !qosName.MatchString(q.Name) {
		return nil, fmt.Errorf("%w: qos name must be lowercase letters, digits, '.', '_' or '-'", service.ErrInvalidInput)
	}
	if err := validate(q); err != nil {
		return nil, err
	}
	if _, err := s.core.GetComputeCluster(ctx, q.ComputeClusterID); err != nil {
		return nil, err
	}
	q.ID = uuid.NewString()
	if err := db.TxFn(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.store.create(ctx, tx, q); err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, CreateEvent, q)
	}); err != nil {
		return nil, fmt.Errorf("create qos: %w", err)
	}
	return q, nil
}

// UpdateQoS replaces a QoS's description, priority, job limits and TRES limits. Its name and cluster stay fixed.
func (s *Service) UpdateQoS(ctx context.Context, q *QoS) (*QoS, error) {
	existing, err := s.store.findByID(ctx, q.ID)
	if err != nil {
		return nil, fmt.Errorf("lookup qos: %w", err)
	}
	if existing == nil || existing.ComputeClusterID != q.ComputeClusterID {
		return nil, service.ErrNotFound
	}
	q.Name, q.AllocationCount = existing.Name, existing.AllocationCount
	if err := validate(q); err != nil {
		return nil, err
	}
	if err := db.TxFn(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.store.update(ctx, tx, q); err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, UpdateEvent, q)
	}); err != nil {
		return nil, fmt.Errorf("update qos: %w", err)
	}
	return q, nil
}

// DeleteQoS removes a QoS no allocation or member grants.
func (s *Service) DeleteQoS(ctx context.Context, clusterID, id string) error {
	existing, err := s.store.findByID(ctx, id)
	if err != nil {
		return fmt.Errorf("lookup qos: %w", err)
	}
	if existing == nil || existing.ComputeClusterID != clusterID {
		return service.ErrNotFound
	}
	if existing.AllocationCount > 0 {
		return fmt.Errorf("%w: qos %q is granted by %d allocations", service.ErrInUse, existing.Name, existing.AllocationCount)
	}
	if err := db.TxFn(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.store.delete(ctx, tx, id); err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, DeleteEvent, existing)
	}); err != nil {
		return fmt.Errorf("delete qos: %w", err)
	}
	return nil
}

// validate checks no count is negative and each resource limit names a distinct resource type, and makes nil limits empty.
func validate(q *QoS) error {
	if q.Priority < 0 || negative(q.MaxWallMinutesPerJob) || negative(q.MaxJobsPerUser) {
		return fmt.Errorf("%w: qos priority and limits must not be negative", service.ErrInvalidInput)
	}
	if q.ResourceLimits == nil {
		q.ResourceLimits = []ResourceLimit{}
	}
	shared := make([]models.ResourceLimit, len(q.ResourceLimits))
	for i, l := range q.ResourceLimits {
		if negative(l.MaxPerUser) {
			return fmt.Errorf("%w: resource limit on %q must not be negative", service.ErrInvalidInput, l.ResourceType)
		}
		shared[i] = l.ResourceLimit
	}
	_, err := service.ValidResourceLimits(shared)
	return err
}

func negative(n *int64) bool { return n != nil && *n < 0 }

// AllocationGrants returns the QoS the allocation grants and its members' own.
func (s *Service) AllocationGrants(ctx context.Context, allocationID string) (*Grants, error) {
	if _, err := s.core.GetComputeAllocation(ctx, allocationID); err != nil {
		return nil, err
	}
	qos, err := s.store.allocationQoS(ctx, allocationID)
	if err != nil {
		return nil, fmt.Errorf("lookup allocation qos: %w", err)
	}
	members, err := s.store.memberQoSByAllocation(ctx, allocationID)
	if err != nil {
		return nil, fmt.Errorf("lookup member qos: %w", err)
	}
	return &Grants{QoS: qos, Members: members}, nil
}

func (s *Service) AllocationQoS(ctx context.Context, allocationID string) ([]string, error) {
	return s.store.allocationQoS(ctx, allocationID)
}

func (s *Service) MembershipQoS(ctx context.Context, membershipID string) ([]string, error) {
	return s.store.membershipQoS(ctx, membershipID)
}

// SetAllocationQoS replaces the QoS the allocation grants its members.
func (s *Service) SetAllocationQoS(ctx context.Context, allocationID string, qos []string) ([]string, error) {
	alloc, err := s.core.GetComputeAllocation(ctx, allocationID)
	if err != nil {
		return nil, err
	}
	current, err := s.store.allocationQoS(ctx, allocationID)
	if err != nil {
		return nil, fmt.Errorf("lookup allocation qos: %w", err)
	}
	if qos == nil {
		qos = []string{}
	}
	if len(qos) == 0 && len(current) > 0 {
		return nil, fmt.Errorf("%w: SLURM cannot clear an allocation's qos", service.ErrInvalidInput)
	}
	if err := s.validateGrant(ctx, alloc.ComputeClusterID, qos); err != nil {
		return nil, err
	}
	if err := db.TxFn(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.store.setAllocationQoS(ctx, tx, allocationID, qos); err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, AllocationGrantEvent, alloc)
	}); err != nil {
		return nil, fmt.Errorf("set allocation qos: %w", err)
	}
	return qos, nil
}

// SetMembershipQoS replaces the member's own QoS. An empty list inherits the allocation's,
// which SLURM cannot do once the member had its own and the allocation has none.
func (s *Service) SetMembershipQoS(ctx context.Context, membershipID string, qos []string) ([]string, error) {
	m, err := s.core.GetComputeAllocationMembership(ctx, membershipID)
	if err != nil {
		return nil, err
	}
	alloc, err := s.core.GetComputeAllocation(ctx, m.ComputeAllocationID)
	if err != nil {
		return nil, err
	}
	previous, err := s.store.membershipQoS(ctx, membershipID)
	if err != nil {
		return nil, fmt.Errorf("lookup member qos: %w", err)
	}
	if len(qos) == 0 {
		qos = nil
		allocQoS, err := s.store.allocationQoS(ctx, alloc.ID)
		if err != nil {
			return nil, fmt.Errorf("lookup allocation qos: %w", err)
		}
		if previous != nil && len(allocQoS) == 0 {
			return nil, fmt.Errorf("%w: SLURM cannot clear a member's qos while the allocation has none", service.ErrInvalidInput)
		}
	}
	if err := s.validateGrant(ctx, alloc.ComputeClusterID, qos); err != nil {
		return nil, err
	}
	if err := db.TxFn(ctx, s.db, func(tx *sql.Tx) error {
		if err := s.store.setMembershipQoS(ctx, tx, membershipID, qos); err != nil {
			return err
		}
		return s.bus.Publish(ctx, tx, MembershipGrantEvent, m)
	}); err != nil {
		return nil, fmt.Errorf("set member qos: %w", err)
	}
	return qos, nil
}

// validateGrant checks the names are distinct and defined on the cluster.
func (s *Service) validateGrant(ctx context.Context, clusterID string, qos []string) error {
	if len(slices.Compact(slices.Sorted(slices.Values(qos)))) != len(qos) {
		return fmt.Errorf("%w: qos names repeat", service.ErrInvalidInput)
	}
	defined, err := s.store.findByCluster(ctx, clusterID)
	if err != nil {
		return fmt.Errorf("lookup qos: %w", err)
	}
	for _, name := range qos {
		if !slices.ContainsFunc(defined, func(q QoS) bool { return q.Name == name }) {
			return fmt.Errorf("%w: qos %q is not defined on the cluster", service.ErrInvalidInput, name)
		}
	}
	return nil
}
