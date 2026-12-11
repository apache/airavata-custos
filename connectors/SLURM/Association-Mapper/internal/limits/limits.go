// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License. You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied. See the License for the
// specific language governing permissions and limitations
// under the License.

// Package limits keeps the TRES limits SLURM applies to an allocation's account
// and a member's user association, and the QoS grant of an allocation's account.
// A change is published as an event, which the association subscriber applies to SLURM.
package limits

import (
	"context"
	"database/sql"
	"fmt"
	"slices"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/internal/db"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/service"
)

// Events this connector publishes for itself.
const (
	AllocationEvent events.EventType = "slurm_allocation::update" // Carries the allocation whose limits or QoS changed.
	MembershipEvent events.EventType = "slurm_membership::update" // Carries the membership whose limits changed.
)

// Scope is the column naming the owner of limits.
type Scope string

const (
	AllocationScope Scope = "compute_allocation_id"
	MembershipScope Scope = "compute_allocation_membership_id"
)

// ResourceLimit caps one TRES. GrpTRES is a pointer only so a missing count is refused rather than read as 0.
type ResourceLimit struct {
	TRES    string `json:"tres"     db:"tres"`     // cpu, mem, gres/gpu
	GrpTRES *int64 `json:"grp_tres" db:"grp_tres"` // Held by all running jobs together
}

// Service manages limits and QoS grants.
type Service struct {
	db    *sqlx.DB
	bus   *events.Bus
	core  service.CoreService
	store *store
}

func NewService(database *sqlx.DB, bus *events.Bus, core service.CoreService) *Service {
	return &Service{db: database, bus: bus, core: core, store: &store{db: database}}
}

// Limits returns the owner's limits, ordered by TRES.
func (s *Service) Limits(ctx context.Context, sc Scope, id string) ([]ResourceLimit, error) {
	return s.store.limits(ctx, sc, id)
}

// QoSGrant returns the allocation's granted QoS names, nil when it has no grant.
func (s *Service) QoSGrant(ctx context.Context, allocationID string) ([]string, error) {
	return s.store.grant(ctx, allocationID)
}

// SetLimits replaces the owner's limits. SLURM clears those left out.
func (s *Service) SetLimits(ctx context.Context, sc Scope, id string, limits []ResourceLimit) ([]ResourceLimit, error) {
	seen := map[string]bool{}
	for _, l := range limits {
		if l.TRES == "" || seen[l.TRES] {
			return nil, fmt.Errorf("%w: each limit needs a distinct tres such as cpu or gres/gpu", service.ErrInvalidInput)
		}
		if l.GrpTRES == nil || *l.GrpTRES < 0 {
			return nil, fmt.Errorf("%w: limit on %q needs a non-negative grp_tres", service.ErrInvalidInput, l.TRES)
		}
		seen[l.TRES] = true
	}
	return limits, s.change(ctx, sc, id, func(tx *sql.Tx) error { return s.store.replaceLimits(ctx, tx, sc, id, limits) })
}

// SetQoSGrant replaces the QoS names an allocation is granted. An empty list removes the grant.
func (s *Service) SetQoSGrant(ctx context.Context, allocationID string, qos []string) ([]string, error) {
	if slices.Contains(qos, "") || len(slices.Compact(slices.Sorted(slices.Values(qos)))) != len(qos) {
		return nil, fmt.Errorf("%w: qos names must be distinct and non-empty", service.ErrInvalidInput)
	}
	return qos, s.change(ctx, AllocationScope, allocationID, func(tx *sql.Tx) error { return s.store.replaceGrant(ctx, tx, allocationID, qos) })
}

// AppliedAssociation returns what Custos last wrote to an association by property, nil if it never wrote one.
// An account association has an empty user.
func (s *Service) AppliedAssociation(ctx context.Context, cluster, account, user string) (map[string]string, error) {
	return s.store.appliedAssociation(ctx, cluster, account, user)
}

// SetAppliedAssociation records state as what Custos last wrote to an association.
func (s *Service) SetAppliedAssociation(ctx context.Context, cluster, account, user string, state map[string]string) error {
	return s.store.replaceAppliedAssociation(ctx, cluster, account, user, state)
}

// change looks up the owner, a missing one being ErrNotFound, then writes and publishes the change in one transaction.
func (s *Service) change(ctx context.Context, sc Scope, id string, write func(tx *sql.Tx) error) error {
	var payload any
	var err error
	if sc == AllocationScope {
		payload, err = s.core.GetComputeAllocation(ctx, id)
	} else {
		payload, err = s.core.GetComputeAllocationMembership(ctx, id)
	}
	if err != nil {
		return err
	}
	return db.TxFn(ctx, s.db, func(tx *sql.Tx) error {
		if err := write(tx); err != nil {
			return err
		}
		// The event graph needs each topic as a constant.
		if sc == AllocationScope {
			return s.bus.Publish(ctx, tx, AllocationEvent, payload)
		}
		return s.bus.Publish(ctx, tx, MembershipEvent, payload)
	})
}
