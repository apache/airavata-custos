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

// AttachResourceToAllocation links a compute allocation resource to a compute
// allocation, recording the resource amount granted to
// the allocation. Both entities must already exist. The link is idempotent —
// if the same (allocation, resource) pair is already linked, ErrAlreadyExists
// is returned.
func (s *Service) AttachResourceToAllocation(ctx context.Context, allocationID, resourceID string, resourceAmount int64) (mapping *models.ComputeAllocationResourceMapping, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		mapping, err = s.AttachResourceToAllocationTx(ctx, tx, allocationID, resourceID, resourceAmount)
		return
	})
	return
}

func (s *Service) AttachResourceToAllocationTx(ctx context.Context, tx *sql.Tx, allocationID, resourceID string, resourceAmount int64) (*models.ComputeAllocationResourceMapping, error) {
	if allocationID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_id is required", ErrInvalidInput)
	}
	if resourceID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_resource_id is required", ErrInvalidInput)
	}
	if resourceAmount < 0 {
		return nil, fmt.Errorf("%w: resource_amount must be non-negative", ErrInvalidInput)
	}

	if alloc, err := s.allocs.FindByID(ctx, allocationID); err != nil {
		return nil, fmt.Errorf("lookup compute allocation: %w", err)
	} else if alloc == nil {
		return nil, fmt.Errorf("%w: compute allocation %q not found", ErrInvalidInput, allocationID)
	}

	if res, err := s.resources.FindByID(ctx, resourceID); err != nil {
		return nil, fmt.Errorf("lookup compute allocation resource: %w", err)
	} else if res == nil {
		return nil, fmt.Errorf("%w: compute allocation resource %q not found", ErrInvalidInput, resourceID)
	}

	if existing, err := s.resourceMappings.FindByPair(ctx, allocationID, resourceID); err != nil {
		return nil, fmt.Errorf("lookup mapping: %w", err)
	} else if existing != nil {
		return nil, fmt.Errorf("%w: resource %q already attached to allocation %q", ErrAlreadyExists, resourceID, allocationID)
	}

	mapping := &models.ComputeAllocationResourceMapping{
		ID:                          newID(),
		ComputeAllocationID:         allocationID,
		ComputeAllocationResourceID: resourceID,
		ResourceAmount:              resourceAmount,
	}
	if err := s.resourceMappings.Create(ctx, tx, mapping); err != nil {
		return nil, fmt.Errorf("attach resource to allocation: %w", err)
	}
	if err := s.eventBus.Publish(ctx, tx, events.ComputeAllocationResourceMappingCreateEvent, mapping); err != nil {
		return nil, fmt.Errorf("attach resource to allocation: %w", err)
	}
	return mapping, nil
}

// UpdateAllocationResourceMapping updates the resource_amount recorded
// against an existing (allocation, resource) mapping.
func (s *Service) UpdateAllocationResourceMapping(ctx context.Context, allocationID, resourceID string, resourceAmount int64) (mapping *models.ComputeAllocationResourceMapping, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		mapping, err = s.UpdateAllocationResourceMappingTx(ctx, tx, allocationID, resourceID, resourceAmount)
		return
	})
	return
}

func (s *Service) UpdateAllocationResourceMappingTx(ctx context.Context, tx *sql.Tx, allocationID, resourceID string, resourceAmount int64) (*models.ComputeAllocationResourceMapping, error) {
	if allocationID == "" || resourceID == "" {
		return nil, fmt.Errorf("%w: allocation and resource ids are required", ErrInvalidInput)
	}
	if resourceAmount < 0 {
		return nil, fmt.Errorf("%w: resource_amount must be non-negative", ErrInvalidInput)
	}

	existing, err := s.resourceMappings.FindByPair(ctx, allocationID, resourceID)
	if err != nil {
		return nil, fmt.Errorf("lookup mapping: %w", err)
	}
	if existing == nil {
		return nil, ErrNotFound
	}

	existing.ResourceAmount = resourceAmount
	if err := s.resourceMappings.Update(ctx, tx, existing); err != nil {
		return nil, fmt.Errorf("update allocation resource mapping: %w", err)
	}
	if err := s.eventBus.Publish(ctx, tx, events.ComputeAllocationResourceMappingUpdateEvent, existing); err != nil {
		return nil, fmt.Errorf("update allocation resource mapping: %w", err)
	}
	return existing, nil
}

// DetachResourceFromAllocation removes the link between a compute allocation
// and a compute allocation resource. Returns ErrNotFound when no such mapping
// exists.
func (s *Service) DetachResourceFromAllocation(ctx context.Context, allocationID, resourceID string) error {
	if allocationID == "" || resourceID == "" {
		return fmt.Errorf("%w: allocation and resource ids are required", ErrInvalidInput)
	}

	existing, err := s.resourceMappings.FindByPair(ctx, allocationID, resourceID)
	if err != nil {
		return fmt.Errorf("lookup mapping: %w", err)
	}
	if existing == nil {
		return ErrNotFound
	}

	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.resourceMappings.DeleteByPair(ctx, tx, allocationID, resourceID); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeAllocationResourceMappingDeleteEvent, existing)
	}); err != nil {
		return fmt.Errorf("detach resource from allocation: %w", err)
	}
	return nil
}

// ListResourcesForAllocation returns every compute allocation resource
// attached to the given compute allocation.
func (s *Service) ListResourcesForAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationResource, error) {
	if allocationID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_id is required", ErrInvalidInput)
	}
	resources, err := s.resourceMappings.FindResourcesByAllocation(ctx, allocationID)
	if err != nil {
		return nil, fmt.Errorf("list resources for allocation: %w", err)
	}
	return resources, nil
}

// ListResourceMappingsForAllocation returns every mapping of the given compute allocation.
func (s *Service) ListResourceMappingsForAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationResourceMapping, error) {
	if allocationID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_id is required", ErrInvalidInput)
	}
	mappings, err := s.resourceMappings.FindByAllocation(ctx, allocationID)
	if err != nil {
		return nil, fmt.Errorf("list resource mappings for allocation: %w", err)
	}
	return mappings, nil
}

// SetAllocationResources makes resourceIDs the allocation's only resources,
// attaching and detaching the difference. Usage on any of them is charged to
// the allocation's SUs at the resource's rate.
func (s *Service) SetAllocationResources(ctx context.Context, allocationID string, resourceIDs []string) error {
	alloc, err := s.GetComputeAllocation(ctx, allocationID)
	if err != nil {
		return err
	}
	want := make(map[string]bool, len(resourceIDs))
	for _, id := range resourceIDs {
		res, err := s.GetComputeAllocationResource(ctx, id)
		if err != nil {
			return err
		}
		if res.ComputeClusterID != alloc.ComputeClusterID {
			return fmt.Errorf("%w: resource %q is not on the allocation's cluster", ErrInvalidInput, id)
		}
		want[id] = true
	}
	current, err := s.ListResourcesForAllocation(ctx, allocationID)
	if err != nil {
		return err
	}
	for _, res := range current {
		if want[res.ID] {
			delete(want, res.ID)
		} else if err := s.DetachResourceFromAllocation(ctx, allocationID, res.ID); err != nil {
			return err
		}
	}
	for id := range want {
		if _, err := s.AttachResourceToAllocation(ctx, allocationID, id, 0); err != nil {
			return err
		}
	}
	return nil
}

// ListAllocationsForResource returns every compute allocation that has the
// given compute allocation resource attached.
func (s *Service) ListAllocationsForResource(ctx context.Context, resourceID string) ([]models.ComputeAllocation, error) {
	if resourceID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_resource_id is required", ErrInvalidInput)
	}
	allocs, err := s.resourceMappings.FindAllocationsByResource(ctx, resourceID)
	if err != nil {
		return nil, fmt.Errorf("list allocations for resource: %w", err)
	}
	return allocs, nil
}
