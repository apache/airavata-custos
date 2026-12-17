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

package service

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// CreateComputeAllocationMembership grants a user a sub-allocation against a
// compute allocation. Both the referenced allocation and user must exist, and
// the (allocation, user) pair must not already have a membership.
// MembershipStatus defaults to ACTIVE when unset.
func (s *Service) CreateComputeAllocationMembership(ctx context.Context, m *models.ComputeAllocationMembership) (created *models.ComputeAllocationMembership, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		created, err = s.CreateComputeAllocationMembershipTx(ctx, tx, m)
		return
	})
	return
}

func (s *Service) CreateComputeAllocationMembershipTx(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationMembership) (*models.ComputeAllocationMembership, error) {
	if m == nil {
		return nil, fmt.Errorf("%w: compute allocation membership is nil", ErrInvalidInput)
	}
	if m.ComputeAllocationID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_id is required", ErrInvalidInput)
	}
	if m.UserID == "" {
		return nil, fmt.Errorf("%w: user_id is required", ErrInvalidInput)
	}

	if alloc, err := s.allocs.FindByIDTx(ctx, tx, m.ComputeAllocationID, store.NoLock); err != nil {
		return nil, fmt.Errorf("lookup compute allocation: %w", err)
	} else if alloc == nil {
		return nil, fmt.Errorf("%w: compute allocation %q not found", ErrInvalidInput, m.ComputeAllocationID)
	}
	if u, err := s.users.FindByIDTx(ctx, tx, m.UserID, store.NoLock); err != nil {
		return nil, fmt.Errorf("lookup user: %w", err)
	} else if u == nil {
		return nil, fmt.Errorf("%w: user %q not found", ErrInvalidInput, m.UserID)
	}

	if existing, err := s.allocMemberships.FindByPairTx(ctx, tx, m.ComputeAllocationID, m.UserID); err != nil {
		return nil, fmt.Errorf("lookup compute allocation membership: %w", err)
	} else if existing != nil {
		return nil, fmt.Errorf("%w: user %q already has a membership on allocation %q", ErrAlreadyExists, m.UserID, m.ComputeAllocationID)
	}

	if m.ID == "" {
		m.ID = newID()
	}
	if m.MembershipStatus == "" {
		m.MembershipStatus = models.ComputeAllocationMembershipActive
	}
	if err := s.defaultMembershipPeriod(ctx, tx, m); err != nil {
		return nil, err
	}

	if err := func() error {
		if err := s.allocMemberships.Create(ctx, tx, m); err != nil {
			return err
		}
		if err := s.ensureStoragesTx(ctx, tx, store.StorageScope{UserID: m.UserID, AllocationID: m.ComputeAllocationID}); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeAllocationMembershipCreateEvent, m)
	}(); err != nil {
		return nil, fmt.Errorf("create compute allocation membership: %w", err)
	}
	return m, nil
}

// defaultMembershipPeriod starts an unstarted membership now and ends an unended one with the allocation's last mapping,
// upcoming ones included. Without mappings the end stays unset, which never expires.
func (s *Service) defaultMembershipPeriod(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationMembership) error {
	if m.StartTime.IsZero() {
		m.StartTime = nowUTC()
	}
	if !m.EndTime.IsZero() {
		return nil
	}
	mappings, err := s.resourceMappings.FindByAllocationTx(ctx, tx, m.ComputeAllocationID, store.NoLock)
	if err != nil {
		return fmt.Errorf("lookup mappings: %w", err)
	}
	for _, mapping := range mappings {
		if mapping.EndTime.After(m.EndTime) {
			m.EndTime = mapping.EndTime
		}
	}
	return nil
}

// GetComputeAllocationMembership retrieves a membership by its ID. Returns
// ErrNotFound when no membership matches.
func (s *Service) GetComputeAllocationMembership(ctx context.Context, id string) (*models.ComputeAllocationMembership, error) {
	m, err := s.allocMemberships.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get compute allocation membership: %w", err)
	}
	if m == nil {
		return nil, ErrNotFound
	}
	return m, nil
}

// ListComputeAllocationMembershipsForAllocation returns memberships for an allocation joined with
// users so each row carries display_name and email. Display fields live on
// store.ComputeAllocationMembershipWithUser, not on the core entity.
func (s *Service) ListComputeAllocationMembershipsForAllocation(ctx context.Context, allocationID string) ([]store.ComputeAllocationMembershipWithUser, error) {
	if allocationID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_id is required", ErrInvalidInput)
	}
	rows, err := s.allocMemberships.FindByAllocationWithUser(ctx, allocationID)
	if err != nil {
		return nil, fmt.Errorf("list members for allocation: %w", err)
	}
	return rows, nil
}

// ListMembersForProject lists the project's members and role holders, one row per user.
func (s *Service) ListMembersForProject(ctx context.Context, projectID string) ([]store.ProjectMember, error) {
	if projectID == "" {
		return nil, fmt.Errorf("%w: project_id is required", ErrInvalidInput)
	}
	rows, err := s.allocMemberships.FindByProjectWithUser(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list members for project: %w", err)
	}
	return rows, nil
}

// ListAllocationsForUser returns every membership held by the given user,
// ordered by start_time ascending.
func (s *Service) ListAllocationsForUser(ctx context.Context, userID string) ([]models.ComputeAllocationMembership, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: user_id is required", ErrInvalidInput)
	}
	rows, err := s.allocMemberships.FindByUser(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list allocations for user: %w", err)
	}
	return rows, nil
}

// UpdateComputeAllocationMembership replaces mutable fields of an existing
// membership. Fields left blank/zero on the supplied record fall back to the
// stored value (so callers can perform partial updates).
func (s *Service) UpdateComputeAllocationMembership(ctx context.Context, m *models.ComputeAllocationMembership) (updated *models.ComputeAllocationMembership, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		updated, err = s.UpdateComputeAllocationMembershipTx(ctx, tx, m)
		return
	})
	return
}

func (s *Service) UpdateComputeAllocationMembershipTx(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationMembership) (*models.ComputeAllocationMembership, error) {
	if m == nil || m.ID == "" {
		return nil, fmt.Errorf("%w: compute allocation membership id is required", ErrInvalidInput)
	}
	existing, err := s.allocMemberships.FindByID(ctx, m.ID)
	if err != nil {
		return nil, fmt.Errorf("lookup compute allocation membership: %w", err)
	}
	if existing == nil {
		return nil, ErrNotFound
	}
	if m.ComputeAllocationID == "" {
		m.ComputeAllocationID = existing.ComputeAllocationID
	}
	if m.UserID == "" {
		m.UserID = existing.UserID
	}
	if m.StartTime.IsZero() {
		m.StartTime = existing.StartTime
	}
	if m.EndTime.IsZero() {
		m.EndTime = existing.EndTime
	}
	if m.MembershipStatus == "" {
		m.MembershipStatus = existing.MembershipStatus
	}

	if err := func() error {
		if err := s.allocMemberships.Update(ctx, tx, m); err != nil {
			return err
		}
		if err := s.ensureStoragesTx(ctx, tx, store.StorageScope{UserID: m.UserID, AllocationID: m.ComputeAllocationID}); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeAllocationMembershipUpdateEvent, m)
	}(); err != nil {
		return nil, fmt.Errorf("update compute allocation membership: %w", err)
	}
	return m, nil
}

// UpdateComputeAllocationMembershipStatus sets the lifecycle status (ACTIVE, INACTIVE, etc.)
// of the membership identified by the given ID. Other fields are preserved.
func (s *Service) UpdateComputeAllocationMembershipStatus(ctx context.Context, id string, status models.ComputeAllocationMembershipStatus) (m *models.ComputeAllocationMembership, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		m, err = s.UpdateComputeAllocationMembershipStatusTx(ctx, tx, id, status)
		return
	})
	return
}

func (s *Service) UpdateComputeAllocationMembershipStatusTx(ctx context.Context, tx *sql.Tx, id string, status models.ComputeAllocationMembershipStatus) (*models.ComputeAllocationMembership, error) {
	if id == "" {
		return nil, fmt.Errorf("%w: compute allocation membership id is required", ErrInvalidInput)
	}
	if status == "" {
		return nil, fmt.Errorf("%w: membership_status is required", ErrInvalidInput)
	}
	existing, err := s.allocMemberships.FindByIDTx(ctx, tx, id)
	if err != nil {
		return nil, fmt.Errorf("lookup compute allocation membership: %w", err)
	}
	if existing == nil {
		return nil, ErrNotFound
	}
	existing.MembershipStatus = status
	if err := func() error {
		if err := s.allocMemberships.Update(ctx, tx, existing); err != nil {
			return err
		}
		if err := s.ensureStoragesTx(ctx, tx, store.StorageScope{UserID: existing.UserID, AllocationID: existing.ComputeAllocationID}); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeAllocationMembershipUpdateEvent, existing)
	}(); err != nil {
		return nil, fmt.Errorf("update compute allocation membership status: %w", err)
	}
	return existing, nil
}

// DeleteComputeAllocationMembership removes a membership by ID.
func (s *Service) DeleteComputeAllocationMembership(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("%w: compute allocation membership id is required", ErrInvalidInput)
	}
	existing, err := s.allocMemberships.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("lookup compute allocation membership: %w", err)
	}
	if existing == nil {
		return ErrNotFound
	}
	if err := s.inTx(ctx, func(tx *sql.Tx) error { return s.deleteComputeAllocationMembershipTx(ctx, tx, *existing) }); err != nil {
		return fmt.Errorf("delete compute allocation membership: %w", err)
	}
	return nil
}

func (s *Service) deleteComputeAllocationMembershipTx(ctx context.Context, tx *sql.Tx, m models.ComputeAllocationMembership) error {
	if err := s.allocMemberships.Delete(ctx, tx, m.ID); err != nil {
		return err
	}
	return s.eventBus.Publish(ctx, tx, events.ComputeAllocationMembershipDeleteEvent, m)
}
