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
	"strconv"

	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/posix"
)

// ListComputeAllocations returns a paginated, filterable slice of compute
// allocations plus a total count.
func (s *Service) ListComputeAllocations(ctx context.Context, f store.AllocationListFilter) ([]models.ComputeAllocation, int, error) {
	rows, total, err := s.allocs.List(ctx, f)
	if err != nil {
		return nil, 0, fmt.Errorf("list compute allocations: %w", err)
	}
	return rows, total, nil
}

// ListComputeAllocationsForParticipant returns the allocations where the
// user holds an active membership, or a governance role on the parent
// project.
func (s *Service) ListComputeAllocationsForParticipant(ctx context.Context, userID string) ([]models.ComputeAllocation, error) {
	if userID == "" {
		return nil, fmt.Errorf("%w: user id is required", ErrInvalidInput)
	}
	rows, err := s.allocs.FindByParticipant(ctx, userID)
	if err != nil {
		return nil, fmt.Errorf("list compute allocations for participant: %w", err)
	}
	return rows, nil
}

// AllocationRoleForUser returns the user's role on the allocation, a
// project-wide role before MEMBER, or "" for none.
func (s *Service) AllocationRoleForUser(ctx context.Context, allocationID, userID string) (models.ProjectRole, error) {
	return s.allocs.RoleForUser(ctx, allocationID, userID)
}

// CreateComputeAllocation persists a new compute allocation. The referenced
// project and compute cluster must already exist. If alloc.ID is empty a new
// UUID is generated. An allocation not created INACTIVE starts and ends on its dates.
func (s *Service) CreateComputeAllocation(ctx context.Context, alloc *models.ComputeAllocation) (created *models.ComputeAllocation, err error) {
	err = s.inTx(ctx, func(tx *sql.Tx) (err error) {
		created, err = s.CreateComputeAllocationTx(ctx, tx, alloc)
		return
	})
	return
}

func (s *Service) CreateComputeAllocationTx(ctx context.Context, tx *sql.Tx, alloc *models.ComputeAllocation) (*models.ComputeAllocation, error) {
	if alloc == nil {
		return nil, fmt.Errorf("%w: compute allocation is nil", ErrInvalidInput)
	}
	if alloc.ProjectID == "" {
		return nil, fmt.Errorf("%w: project_id is required", ErrInvalidInput)
	}
	if alloc.ComputeClusterID == "" {
		return nil, fmt.Errorf("%w: compute_cluster_id is required", ErrInvalidInput)
	}
	if alloc.ID == "" {
		alloc.ID = newID()
	}
	if alloc.Status != models.ComputeAllocationInactive {
		alloc.Status = models.ComputeAllocationWaiting
	}
	alloc.StartTime, alloc.EndTime = utcDay(alloc.StartTime), utcDay(alloc.EndTime)

	proj, err := s.projs.FindByIDTx(ctx, tx, alloc.ProjectID, store.NoLock)
	if err != nil {
		return nil, fmt.Errorf("lookup project: %w", err)
	} else if proj == nil {
		return nil, fmt.Errorf("%w: project %q not found", ErrInvalidInput, alloc.ProjectID)
	}
	alloc.Name = proj.OriginatedID

	if cluster, err := s.clusters.FindByIDTx(ctx, tx, alloc.ComputeClusterID); err != nil {
		return nil, fmt.Errorf("lookup compute cluster: %w", err)
	} else if cluster == nil {
		return nil, fmt.Errorf("%w: compute cluster %q not found", ErrInvalidInput, alloc.ComputeClusterID)
	}

	// Named after the project's ref, the name the portal shows. A numbered suffix keeps another project's group apart.
	siblings, err := s.allocs.FindByClusterTx(ctx, tx, alloc.ComputeClusterID)
	if err != nil {
		return nil, fmt.Errorf("lookup cluster allocations: %w", err)
	}
	taken := map[string]bool{}
	for _, a := range siblings {
		if a.PosixGroup != nil {
			taken[*a.PosixGroup] = true
		}
	}
	base := posix.ProjectRef(*proj)
	group := base[:min(len(base), posix.MaxLoginLen)]
	for n := 2; taken[group]; n++ {
		suffix := "-" + strconv.Itoa(n)
		group = base[:min(len(base), posix.MaxLoginLen-len(suffix))] + suffix
	}
	alloc.PosixGroup = &group
	// A renewal shares its project's group on the cluster, so its members keep the project's storages.
	for _, a := range siblings {
		if a.PosixGroup != nil && a.ProjectID == alloc.ProjectID {
			alloc.PosixGroup = a.PosixGroup
		}
	}

	if err := func() error {
		if err := s.allocs.Create(ctx, tx, alloc); err != nil {
			return err
		}
		if err := s.eventBus.Publish(ctx, tx, events.ComputeAllocationCreateEvent, alloc); err != nil {
			return err
		}
		return s.settleAllocationsTx(ctx, tx, alloc.ProjectID, alloc.ComputeClusterID, alloc.ID)
	}(); err != nil {
		return nil, fmt.Errorf("create compute allocation: %w", err)
	}
	return s.allocs.FindByIDTx(ctx, tx, alloc.ID, store.NoLock)
}

// GetComputeAllocation retrieves a compute allocation by its ID. Returns
// ErrNotFound when no allocation matches.
func (s *Service) GetComputeAllocation(ctx context.Context, id string) (*models.ComputeAllocation, error) {
	a, err := s.allocs.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get compute allocation: %w", err)
	}
	if a == nil {
		return nil, ErrNotFound
	}
	return a, nil
}

// ListComputeAllocationsByProject returns every compute allocation attached to a project.
func (s *Service) ListComputeAllocationsByProject(ctx context.Context, projectID string) ([]models.ComputeAllocation, error) {
	allocs, err := s.allocs.FindByProject(ctx, projectID)
	if err != nil {
		return nil, fmt.Errorf("list compute allocations by project: %w", err)
	}
	return allocs, nil
}

// ListComputeAllocationsByCluster returns every compute allocation attached to a cluster.
func (s *Service) ListComputeAllocationsByCluster(ctx context.Context, clusterID string) ([]models.ComputeAllocation, error) {
	allocs, err := s.allocs.FindByCluster(ctx, clusterID)
	if err != nil {
		return nil, fmt.Errorf("list compute allocations by cluster: %w", err)
	}
	return allocs, nil
}

// UpdateComputeAllocation persists changes to an existing compute allocation.
func (s *Service) UpdateComputeAllocation(ctx context.Context, alloc *models.ComputeAllocation) error {
	return s.inTx(ctx, func(tx *sql.Tx) error {
		return s.UpdateComputeAllocationTx(ctx, tx, alloc)
	})
}

func (s *Service) UpdateComputeAllocationTx(ctx context.Context, tx *sql.Tx, alloc *models.ComputeAllocation) error {
	if alloc == nil || alloc.ID == "" {
		return fmt.Errorf("%w: compute allocation id is required", ErrInvalidInput)
	}
	alloc.StartTime, alloc.EndTime = utcDay(alloc.StartTime), utcDay(alloc.EndTime)
	if err := func() error {
		stored, _, err := s.lockAllocationTx(ctx, tx, alloc.ID)
		if err != nil {
			return err
		}
		// Its dates and the project's other allocations decide whether a requested one starts.
		if alloc.Status == models.ComputeAllocationActive && stored.Status != models.ComputeAllocationActive {
			alloc.Status = models.ComputeAllocationWaiting
		}
		if err := s.writeAllocationTx(ctx, tx, alloc); err != nil {
			return err
		}
		if err := s.settleAllocationsTx(ctx, tx, alloc.ProjectID, alloc.ComputeClusterID, alloc.ID); err != nil {
			return err
		}
		if stored, err = s.allocs.FindByIDTx(ctx, tx, alloc.ID, store.NoLock); err == nil {
			*alloc = *stored
		}
		return err
	}(); err != nil {
		return fmt.Errorf("update compute allocation: %w", err)
	}
	return nil
}

// MarkComputeAllocationGroupProvisioned stamps group_provisioned_at and publishes the group provision event the first time only.
func (s *Service) MarkComputeAllocationGroupProvisioned(ctx context.Context, id string) error {
	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		alloc, err := s.allocs.FindByIDTx(ctx, tx, id, store.NoLock)
		if err != nil || alloc == nil {
			return err
		}
		return s.markGroupProvisionedTx(ctx, tx, alloc)
	}); err != nil {
		return fmt.Errorf("mark compute allocation group provisioned: %w", err)
	}
	return nil
}

func (s *Service) markGroupProvisionedTx(ctx context.Context, tx *sql.Tx, alloc *models.ComputeAllocation) error {
	now := nowUTC()
	firstTime, err := s.allocs.MarkGroupProvisioned(ctx, tx, alloc.ID, now)
	if err != nil || !firstTime {
		return err
	}
	alloc.GroupProvisionedAt = &now
	if err := s.ensureStoragesTx(ctx, tx, store.StorageScope{AllocationID: alloc.ID}); err != nil {
		return err
	}
	if err := s.eventBus.Publish(ctx, tx, events.ComputeAllocationGroupProvisionEvent, alloc); err != nil {
		return err
	}
	return nil
}

// DeleteComputeAllocation removes a compute allocation by ID.
func (s *Service) DeleteComputeAllocation(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("%w: compute allocation id is required", ErrInvalidInput)
	}
	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		alloc, _, err := s.lockAllocationTx(ctx, tx, id)
		if err != nil {
			return err
		}
		if err := s.allocs.Delete(ctx, tx, id); err != nil {
			return err
		}
		if err := s.ensureStoragesTx(ctx, tx, store.StorageScope{ClusterID: alloc.ComputeClusterID}); err != nil {
			return err
		}
		if err := s.eventBus.Publish(ctx, tx, events.ComputeAllocationDeleteEvent, alloc); err != nil {
			return err
		}
		return s.settleAllocationsTx(ctx, tx, alloc.ProjectID, alloc.ComputeClusterID, alloc.ID)
	}); err != nil {
		return fmt.Errorf("delete compute allocation: %w", err)
	}
	return nil
}
