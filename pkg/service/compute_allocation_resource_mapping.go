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
	"cmp"
	"context"
	"database/sql"
	"fmt"
	"time"

	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// AttachResourceToAllocation links a compute cluster resource to a compute
// allocation, recording the SU amount granted to the allocation for start to
// end. Both entities must already exist. A period overlapping one of the
// resource's mappings is ErrInvalidInput.
func (s *Service) AttachResourceToAllocation(ctx context.Context, allocationID, resourceID string, suAmount int64, start, end time.Time) (mapping *models.ComputeAllocationResourceMapping, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		mapping, err = s.AttachResourceToAllocationTx(ctx, tx, allocationID, resourceID, suAmount, start, end, mappingAdjustment)
		return
	})
	return
}

// mappingAdjustment is the diff type of a mapping write made through the API.
const mappingAdjustment = "ADJUSTMENT"

func (s *Service) AttachResourceToAllocationTx(ctx context.Context, tx *sql.Tx, allocationID, resourceID string, suAmount int64, start, end time.Time, diffType string) (*models.ComputeAllocationResourceMapping, error) {
	if allocationID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_id is required", ErrInvalidInput)
	}
	if resourceID == "" {
		return nil, fmt.Errorf("%w: compute_cluster_resource_id is required", ErrInvalidInput)
	}
	if suAmount < 0 {
		return nil, fmt.Errorf("%w: su_amount must be non-negative", ErrInvalidInput)
	}
	if err := checkMappingPeriod(start, end); err != nil {
		return nil, err
	}

	// The lock serializes attaches, as the overlap check locks no row on a first attach.
	if alloc, err := s.allocs.FindByIDTx(ctx, tx, allocationID, store.NoKeyUpdateLock); err != nil {
		return nil, fmt.Errorf("lookup compute allocation: %w", err)
	} else if alloc == nil {
		return nil, fmt.Errorf("%w: compute allocation %q not found", ErrInvalidInput, allocationID)
	}

	if res, err := s.resources.FindByIDTx(ctx, tx, resourceID); err != nil {
		return nil, fmt.Errorf("lookup compute cluster resource: %w", err)
	} else if res == nil {
		return nil, fmt.Errorf("%w: compute cluster resource %q not found", ErrInvalidInput, resourceID)
	}

	if err := s.checkMappingOverlapTx(ctx, tx, allocationID, resourceID, "", start, end); err != nil {
		return nil, err
	}

	mapping := &models.ComputeAllocationResourceMapping{
		ID:                       newID(),
		ComputeAllocationID:      allocationID,
		ComputeClusterResourceID: resourceID,
		SUAmount:                 suAmount,
		StartTime:                start,
		EndTime:                  end,
	}
	if err := func() error {
		if err := s.resourceMappings.Create(ctx, tx, mapping); err != nil {
			return err
		}
		if err := s.recordMappingChange(ctx, tx, mapping, diffType, suAmount); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeAllocationResourceMappingCreateEvent, mapping)
	}(); err != nil {
		return nil, fmt.Errorf("attach resource to allocation: %w", err)
	}
	return mapping, nil
}

func checkMappingPeriod(start, end time.Time) error {
	if start.IsZero() || end.IsZero() {
		return fmt.Errorf("%w: start_time and end_time are required", ErrInvalidInput)
	}
	if !end.After(start) {
		return fmt.Errorf("%w: end_time must be after start_time", ErrInvalidInput)
	}
	return nil
}

// checkMappingOverlapTx rejects a period of the pair that overlaps any of its other mappings than exceptID.
func (s *Service) checkMappingOverlapTx(ctx context.Context, tx *sql.Tx, allocationID, resourceID, exceptID string, start, end time.Time) error {
	existing, err := s.resourceMappings.FindByPairTx(ctx, tx, allocationID, resourceID)
	if err != nil {
		return fmt.Errorf("lookup mappings: %w", err)
	}
	for _, m := range existing {
		// Each period runs through its end date.
		if m.ID != exceptID && m.StartTime.Before(end.AddDate(0, 0, 1)) && start.Before(m.EndTime.AddDate(0, 0, 1)) {
			return fmt.Errorf("%w: resource %q on allocation %q already has a period from %s to %s", ErrInvalidInput, resourceID, allocationID, m.StartTime, m.EndTime)
		}
	}
	return nil
}

// UpdateAllocationResourceMapping updates the su_amount recorded
// against the current mapping of an (allocation, resource) pair.
func (s *Service) UpdateAllocationResourceMapping(ctx context.Context, allocationID, resourceID string, suAmount int64) (mapping *models.ComputeAllocationResourceMapping, err error) {
	if allocationID == "" || resourceID == "" {
		return nil, fmt.Errorf("%w: allocation and resource ids are required", ErrInvalidInput)
	}
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		existing, err := s.GetCurrentResourceMappingTx(ctx, tx, allocationID, resourceID)
		if err != nil {
			return err
		}
		if existing == nil {
			return ErrNotFound
		}
		next := *existing
		next.SUAmount = suAmount
		mapping, err = s.UpdateAllocationResourceMappingTx(ctx, tx, existing, &next, mappingAdjustment)
		return
	})
	return
}

// UpdateAllocationResourceMappingTx moves current, read locked in tx, to next's SUs and dates and records the change as a diff.
func (s *Service) UpdateAllocationResourceMappingTx(ctx context.Context, tx *sql.Tx, current, next *models.ComputeAllocationResourceMapping, diffType string) (*models.ComputeAllocationResourceMapping, error) {
	if next.SUAmount < 0 {
		return nil, fmt.Errorf("%w: su_amount must be non-negative", ErrInvalidInput)
	}
	if err := checkMappingPeriod(next.StartTime, next.EndTime); err != nil {
		return nil, err
	}
	if err := s.checkMappingOverlapTx(ctx, tx, next.ComputeAllocationID, next.ComputeClusterResourceID, next.ID, next.StartTime, next.EndTime); err != nil {
		return nil, err
	}
	if err := func() error {
		if err := s.resourceMappings.Update(ctx, tx, next); err != nil {
			return err
		}
		if err := s.recordMappingChange(ctx, tx, next, diffType, next.SUAmount-current.SUAmount); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeAllocationResourceMappingUpdateEvent, next)
	}(); err != nil {
		return nil, fmt.Errorf("update allocation resource mapping: %w", err)
	}
	return next, nil
}

// DetachResourceFromAllocation removes the current mapping of a compute allocation
// and a compute cluster resource. Returns ErrNotFound when no such mapping
// exists.
func (s *Service) DetachResourceFromAllocation(ctx context.Context, allocationID, resourceID string) error {
	if allocationID == "" || resourceID == "" {
		return fmt.Errorf("%w: allocation and resource ids are required", ErrInvalidInput)
	}

	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		existing, err := s.GetCurrentResourceMappingTx(ctx, tx, allocationID, resourceID)
		if err != nil {
			return err
		}
		if existing == nil {
			return ErrNotFound
		}
		if err := s.resourceMappings.DeleteByID(ctx, tx, existing.ID); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeAllocationResourceMappingDeleteEvent, existing)
	}); err != nil {
		return fmt.Errorf("detach resource from allocation: %w", err)
	}
	return nil
}

// ListResourcesForAllocation returns every compute cluster resource with an
// active or future mapping on the given compute allocation.
func (s *Service) ListResourcesForAllocation(ctx context.Context, allocationID string) ([]models.ComputeClusterResource, error) {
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

// ListResourceMappingsForPairTx returns the mappings of an (allocation, resource) pair by start, locked in tx.
func (s *Service) ListResourceMappingsForPairTx(ctx context.Context, tx *sql.Tx, allocationID, resourceID string) ([]models.ComputeAllocationResourceMapping, error) {
	mappings, err := s.resourceMappings.FindByPairTx(ctx, tx, allocationID, resourceID)
	if err != nil {
		return nil, fmt.Errorf("list resource mappings for pair: %w", err)
	}
	return mappings, nil
}

// SetAllocationResources makes resourceIDs the allocation's only resources,
// detaching the others' active and future mappings, keeping ended ones, and
// attaching the new ones with their suAmounts for start to end. Usage on any of them is charged to the
// allocation's SUs at the resource's rate.
func (s *Service) SetAllocationResources(ctx context.Context, allocationID string, resourceIDs []string, suAmounts map[string]int64, start, end time.Time) error {
	alloc, err := s.GetComputeAllocation(ctx, allocationID)
	if err != nil {
		return err
	}
	want := make(map[string]bool, len(resourceIDs))
	for _, id := range resourceIDs {
		res, err := s.GetComputeClusterResource(ctx, id)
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
	dropped := map[string]bool{}
	for _, res := range current {
		if want[res.ID] {
			delete(want, res.ID)
		} else {
			dropped[res.ID] = true
		}
	}
	if len(want) > 0 {
		if err := checkMappingPeriod(start, end); err != nil {
			return err
		}
	}
	now := time.Now()
	for id := range dropped {
		if err := s.inTx(ctx, func(tx *sql.Tx) error {
			mappings, err := s.resourceMappings.FindByPairTx(ctx, tx, allocationID, id)
			if err != nil {
				return err
			}
			for _, m := range mappings {
				if !now.Before(m.EndTime.AddDate(0, 0, 1)) {
					continue // Ended periods stay.
				}
				if err := s.resourceMappings.DeleteByID(ctx, tx, m.ID); err != nil {
					return err
				}
				if err := s.eventBus.Publish(ctx, tx, events.ComputeAllocationResourceMappingDeleteEvent, &m); err != nil {
					return err
				}
			}
			return nil
		}); err != nil {
			return fmt.Errorf("detach resource from allocation: %w", err)
		}
	}
	for id := range want {
		if _, err := s.AttachResourceToAllocation(ctx, allocationID, id, suAmounts[id], start, end); err != nil {
			return err
		}
	}
	return nil
}

// setActiveSUsTx sets the allocation's active mappings to total target SUs, in proportion to their current SUs (evenly
// when all hold none).
func (s *Service) setActiveSUsTx(ctx context.Context, tx *sql.Tx, allocationID string, target int64, diffType string) error {
	if target < 0 {
		return fmt.Errorf("%w: su_amount must be non-negative", ErrInvalidInput)
	}
	mappings, err := s.resourceMappings.FindByAllocationTx(ctx, tx, allocationID, store.UpdateLock)
	if err != nil {
		return fmt.Errorf("lookup mappings: %w", err)
	}
	now := time.Now()
	var active []models.ComputeAllocationResourceMapping
	var sum int64
	for _, m := range mappings {
		if !m.StartTime.After(now) && now.Before(m.EndTime.AddDate(0, 0, 1)) {
			active, sum = append(active, m), sum+m.SUAmount
		}
	}
	if len(active) == 0 {
		return fmt.Errorf("%w: allocation %q has no active resource mapping to take the SUs", ErrInvalidInput, allocationID)
	}
	var cum int64
	for i := range active {
		weight, total := active[i].SUAmount, sum
		if sum == 0 {
			weight, total = 1, int64(len(active))
		}
		next := active[i]
		next.SUAmount = target*(cum+weight)/total - target*cum/total
		cum += weight
		if next.SUAmount == active[i].SUAmount {
			continue
		}
		if _, err := s.UpdateAllocationResourceMappingTx(ctx, tx, &active[i], &next, diffType); err != nil {
			return err
		}
	}
	return nil
}

// GetCurrentResourceMappingTx returns the pair's mapping that writes without a period act on, locked in tx: its active
// one, else its next to start, else its last to end; nil if the pair has none.
func (s *Service) GetCurrentResourceMappingTx(ctx context.Context, tx *sql.Tx, allocationID, resourceID string) (*models.ComputeAllocationResourceMapping, error) {
	mappings, err := s.resourceMappings.FindByPairTx(ctx, tx, allocationID, resourceID)
	if err != nil {
		return nil, fmt.Errorf("lookup current mapping: %w", err)
	}
	now := time.Now()
	var active, next, ended *models.ComputeAllocationResourceMapping
	for i, m := range mappings { // By start, and periods do not overlap.
		switch {
		case m.StartTime.After(now):
			next = cmp.Or(next, &mappings[i])
		case now.Before(m.EndTime.AddDate(0, 0, 1)):
			active = &mappings[i]
		default:
			ended = &mappings[i]
		}
	}
	return cmp.Or(active, next, ended), nil
}

// ListAllocationsForResource returns every compute allocation that has the
// given compute cluster resource attached.
func (s *Service) ListAllocationsForResource(ctx context.Context, resourceID string) ([]models.ComputeAllocation, error) {
	if resourceID == "" {
		return nil, fmt.Errorf("%w: compute_cluster_resource_id is required", ErrInvalidInput)
	}
	allocs, err := s.resourceMappings.FindAllocationsByResource(ctx, resourceID)
	if err != nil {
		return nil, fmt.Errorf("list allocations for resource: %w", err)
	}
	return allocs, nil
}
