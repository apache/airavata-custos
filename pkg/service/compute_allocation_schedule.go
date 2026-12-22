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
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"time"

	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

const allocationStatusChangeDiff = "ALLOCATION_STATUS_CHANGE"

// StartAllocationSchedule starts and ends allocations on their dates until ctx is cancelled.
func (s *Service) StartAllocationSchedule(ctx context.Context) {
	ticker := time.NewTicker(ReconcileInterval)
	defer ticker.Stop()
	for {
		if err := s.settleDueAllocations(ctx); err != nil && ctx.Err() == nil {
			slog.ErrorContext(ctx, "allocations not started or ended on their dates", "error", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}

func (s *Service) settleDueAllocations(ctx context.Context) error {
	due, err := s.allocs.FindDue(ctx, utcDay(nowUTC()))
	if err != nil {
		return err
	}
	var errs []error
	for _, d := range due {
		errs = append(errs, s.inTx(ctx, func(tx *sql.Tx) error { return s.settleAllocationsTx(ctx, tx, d.ProjectID, d.ComputeClusterID, "") }))
	}
	return errors.Join(errs...)
}

// lockAllocationTx locks the project's allocations on the allocation's cluster, always in the same order so transactions
// do not deadlock, and returns the allocation and all of them.
func (s *Service) lockAllocationTx(ctx context.Context, tx *sql.Tx, id string) (*models.ComputeAllocation, []models.ComputeAllocation, error) {
	alloc, err := s.allocs.FindByIDTx(ctx, tx, id, store.NoLock)
	if err != nil {
		return nil, nil, err
	} else if alloc == nil {
		return nil, nil, ErrNotFound
	}
	allocs, err := s.allocs.LockByProjectAndCluster(ctx, tx, alloc.ProjectID, alloc.ComputeClusterID)
	if err != nil {
		return nil, nil, err
	}
	i := slices.IndexFunc(allocs, func(a models.ComputeAllocation) bool { return a.ID == id })
	if i < 0 {
		return nil, nil, ErrNotFound
	}
	return &allocs[i], allocs, nil
}

// settleAllocationsTx ends the project's allocations on the cluster whose period is over, then starts the waiting one
// whose period holds today unless another is active or an admin has to decide a conflict. It records a diff for each but
// changedID, whose change the caller records.
func (s *Service) settleAllocationsTx(ctx context.Context, tx *sql.Tx, projectID, clusterID, changedID string) error {
	set := func(a *models.ComputeAllocation, status models.ComputeAllocationStatus, why string) error {
		if a.ID == changedID {
			a.Status = status
			return s.writeAllocationTx(ctx, tx, a)
		}
		return s.setAllocationStatusTx(ctx, tx, a, status, why)
	}
	today := utcDay(nowUTC())
	allocs, err := s.allocs.LockByProjectAndCluster(ctx, tx, projectID, clusterID)
	if err != nil {
		return err
	}
	for _, a := range allocs {
		if a.EndTime.Before(today) && (a.Status == models.ComputeAllocationActive || a.Status == models.ComputeAllocationWaiting) {
			if err := set(&a, models.ComputeAllocationEnded, "Reached its end date"); err != nil {
				return err
			}
		}
	}
	// Read again: an allocation that just ended no longer conflicts.
	if allocs, err = s.allocs.LockByProjectAndCluster(ctx, tx, projectID, clusterID); err != nil {
		return err
	}
	if slices.ContainsFunc(allocs, func(a models.ComputeAllocation) bool { return a.Status == models.ComputeAllocationActive }) {
		return nil
	}
	for _, a := range allocs {
		if a.Status == models.ComputeAllocationWaiting && a.ConflictsWith == nil && !a.StartTime.After(today) {
			return set(&a, models.ComputeAllocationActive, "Reached its start date")
		}
	}
	return nil
}

func (s *Service) setAllocationStatusTx(ctx context.Context, tx *sql.Tx, a *models.ComputeAllocation, status models.ComputeAllocationStatus, why string) error {
	a.Status = status
	if err := s.writeAllocationTx(ctx, tx, a); err != nil {
		return err
	}
	_, err := s.CreateComputeAllocationDiffTx(ctx, tx, &models.ComputeAllocationDiff{
		ComputeAllocationID: a.ID,
		DiffType:            allocationStatusChangeDiff,
		Status:              status,
		Description:         why,
	})
	return err
}

// writeAllocationTx saves the allocation as it is, with its members' end dates, its storages and event.
func (s *Service) writeAllocationTx(ctx context.Context, tx *sql.Tx, a *models.ComputeAllocation) error {
	if err := s.allocMemberships.MoveEndTime(ctx, tx, a.ID, a.EndTime); err != nil {
		return err
	}
	if err := s.allocs.Update(ctx, tx, a); err != nil {
		return err
	}
	if err := s.ensureStoragesTx(ctx, tx, store.StorageScope{AllocationID: a.ID}); err != nil {
		return err
	}
	return s.eventBus.Publish(ctx, tx, events.ComputeAllocationUpdateEvent, a)
}

// ResolveAllocationConflict keeps one of a waiting allocation and the one it conflicts with, and moves the other's dates
// out of its way: the later one starts the day after the earlier one kept ends, or the earlier one ends the day before
// the later one kept starts, today at the earliest. One turned off early ends by today.
func (s *Service) ResolveAllocationConflict(ctx context.Context, waitingID, keepID string) (*models.ComputeAllocation, error) {
	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		waiting, allocs, err := s.lockAllocationTx(ctx, tx, waitingID)
		if err != nil {
			return err
		}
		if waiting.ConflictsWith == nil {
			return fmt.Errorf("%w: allocation %q has no conflict", ErrInvalidInput, waitingID)
		}
		other := &allocs[slices.IndexFunc(allocs, func(a models.ComputeAllocation) bool { return a.ID == *waiting.ConflictsWith })]
		kept, dropped := waiting, other
		if keepID == other.ID {
			kept, dropped = other, waiting
		} else if keepID != waiting.ID {
			return fmt.Errorf("%w: allocation %q is not part of the conflict", ErrInvalidInput, keepID)
		}

		if kept.StartTime.Before(dropped.StartTime) || kept == other && kept.StartTime.Equal(dropped.StartTime) {
			if next := models.EndOfPeriod(kept.EndTime); next.After(dropped.StartTime) {
				dropped.StartTime = next
			}
			dropped.Status = models.ComputeAllocationWaiting
		} else {
			today := utcDay(nowUTC())
			if kept.StartTime.Before(today) && kept.Status != models.ComputeAllocationActive {
				kept.StartTime = today
			}
			if !dropped.EndTime.Before(kept.StartTime) {
				dropped.EndTime = kept.StartTime.AddDate(0, 0, -1)
			}
			if dropped.Status == models.ComputeAllocationInactive {
				dropped.Status = models.ComputeAllocationEnded
				if dropped.EndTime.After(today) {
					dropped.EndTime = today
				}
			}
		}
		if err := s.setAllocationStatusTx(ctx, tx, dropped, dropped.Status, fmt.Sprintf("An administrator kept conflicting allocation %s", kept.ID)); err != nil {
			return err
		}
		if kept.Status != models.ComputeAllocationActive {
			kept.Status = models.ComputeAllocationWaiting
		}
		if err := s.setAllocationStatusTx(ctx, tx, kept, kept.Status, fmt.Sprintf("An administrator kept it over conflicting allocation %s", dropped.ID)); err != nil {
			return err
		}
		return s.settleAllocationsTx(ctx, tx, kept.ProjectID, kept.ComputeClusterID, "")
	}); err != nil {
		return nil, fmt.Errorf("resolve allocation conflict: %w", err)
	}
	return s.GetComputeAllocation(ctx, waitingID)
}
