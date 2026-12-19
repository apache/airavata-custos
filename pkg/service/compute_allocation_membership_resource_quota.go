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

	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// CreateComputeAllocationMembershipResourceQuota records a per-resource
// quota of the SU amount granted to the membership. The referenced
// membership and resource must exist, and the (membership, resource) pair
// must not already have a quota.
func (s *Service) CreateComputeAllocationMembershipResourceQuota(ctx context.Context, o *models.ComputeAllocationMembershipResourceQuota) (quota *models.ComputeAllocationMembershipResourceQuota, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		quota, err = s.CreateComputeAllocationMembershipResourceQuotaTx(ctx, tx, o)
		return
	})
	return
}

func (s *Service) CreateComputeAllocationMembershipResourceQuotaTx(ctx context.Context, tx *sql.Tx, o *models.ComputeAllocationMembershipResourceQuota) (*models.ComputeAllocationMembershipResourceQuota, error) {
	if o == nil {
		return nil, fmt.Errorf("%w: membership resource quota is nil", ErrInvalidInput)
	}
	if o.ComputeAllocationMembershipID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_membership_id is required", ErrInvalidInput)
	}
	if o.ComputeClusterResourceID == "" {
		return nil, fmt.Errorf("%w: compute_cluster_resource_id is required", ErrInvalidInput)
	}
	if o.SUAmount != nil && *o.SUAmount < 0 {
		return nil, fmt.Errorf("%w: su_amount must be non-negative", ErrInvalidInput)
	}

	if m, err := s.allocMemberships.FindByIDTx(ctx, tx, o.ComputeAllocationMembershipID); err != nil {
		return nil, fmt.Errorf("lookup compute allocation membership: %w", err)
	} else if m == nil {
		return nil, fmt.Errorf("%w: compute allocation membership %q not found",
			ErrInvalidInput, o.ComputeAllocationMembershipID)
	}
	if r, err := s.resources.FindByIDTx(ctx, tx, o.ComputeClusterResourceID); err != nil {
		return nil, fmt.Errorf("lookup compute cluster resource: %w", err)
	} else if r == nil {
		return nil, fmt.Errorf("%w: compute cluster resource %q not found",
			ErrInvalidInput, o.ComputeClusterResourceID)
	}

	if existing, err := s.membershipQuotas.FindByPair(ctx, o.ComputeAllocationMembershipID, o.ComputeClusterResourceID); err != nil {
		return nil, fmt.Errorf("lookup membership resource quota: %w", err)
	} else if existing != nil {
		return nil, fmt.Errorf("%w: quota already exists for membership %q resource %q",
			ErrAlreadyExists, o.ComputeAllocationMembershipID, o.ComputeClusterResourceID)
	}

	if o.ID == "" {
		o.ID = newID()
	}

	if err := s.membershipQuotas.Create(ctx, tx, o); err != nil {
		return nil, fmt.Errorf("create membership resource quota: %w", err)
	}
	if err := s.eventBus.Publish(ctx, tx, events.ComputeAllocationMembershipResourceQuotaCreateEvent, o); err != nil {
		return nil, fmt.Errorf("create membership resource quota: %w", err)
	}
	return o, nil
}

// GetComputeAllocationMembershipResourceQuotaByPair retrieves the quota
// for the given (membership, resource) pair.
func (s *Service) GetComputeAllocationMembershipResourceQuotaByPair(ctx context.Context, membershipID, resourceID string) (*models.ComputeAllocationMembershipResourceQuota, error) {
	if membershipID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_membership_id is required", ErrInvalidInput)
	}
	if resourceID == "" {
		return nil, fmt.Errorf("%w: compute_cluster_resource_id is required", ErrInvalidInput)
	}
	o, err := s.membershipQuotas.FindByPair(ctx, membershipID, resourceID)
	if err != nil {
		return nil, fmt.Errorf("get membership resource quota by pair: %w", err)
	}
	if o == nil {
		return nil, ErrNotFound
	}
	return o, nil
}

// ListQuotasForComputeAllocationMembership returns every resource quota recorded
// against the given membership.
func (s *Service) ListQuotasForComputeAllocationMembership(ctx context.Context, membershipID string) ([]models.ComputeAllocationMembershipResourceQuota, error) {
	if membershipID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_membership_id is required", ErrInvalidInput)
	}
	rows, err := s.membershipQuotas.FindByMembership(ctx, membershipID)
	if err != nil {
		return nil, fmt.Errorf("list quotas for membership: %w", err)
	}
	return rows, nil
}

// UpdateComputeAllocationMembershipResourceQuota replaces the SU amount of
// the quota on the (membership, resource) pair of o.
func (s *Service) UpdateComputeAllocationMembershipResourceQuota(ctx context.Context, o *models.ComputeAllocationMembershipResourceQuota) (*models.ComputeAllocationMembershipResourceQuota, error) {
	if o == nil {
		return nil, fmt.Errorf("%w: membership resource quota is nil", ErrInvalidInput)
	}
	if o.SUAmount != nil && *o.SUAmount < 0 {
		return nil, fmt.Errorf("%w: su_amount must be non-negative", ErrInvalidInput)
	}
	existing, err := s.GetComputeAllocationMembershipResourceQuotaByPair(ctx, o.ComputeAllocationMembershipID, o.ComputeClusterResourceID)
	if err != nil {
		return nil, err
	}
	o.ID = existing.ID

	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.membershipQuotas.Update(ctx, tx, o); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeAllocationMembershipResourceQuotaUpdateEvent, o)
	}); err != nil {
		return nil, fmt.Errorf("update membership resource quota: %w", err)
	}
	return o, nil
}

// DeleteComputeAllocationMembershipResourceQuota removes the quota on the
// given (membership, resource) pair.
func (s *Service) DeleteComputeAllocationMembershipResourceQuota(ctx context.Context, membershipID, resourceID string) error {
	existing, err := s.GetComputeAllocationMembershipResourceQuotaByPair(ctx, membershipID, resourceID)
	if err != nil {
		return err
	}
	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.membershipQuotas.Delete(ctx, tx, existing.ID); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeAllocationMembershipResourceQuotaDeleteEvent, existing)
	}); err != nil {
		return fmt.Errorf("delete membership resource quota: %w", err)
	}
	return nil
}
