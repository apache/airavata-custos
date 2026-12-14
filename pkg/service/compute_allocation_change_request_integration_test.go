//go:build integration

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
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/apache/airavata-custos/pkg/models"
)

// Make sure approving with only change_status and approver_id keeps the
// requested amount, status and reason.
func TestApproveChangeRequestKeepsRequestedFields(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	pi := seedUser(t, database, fmt.Sprintf("cr-%s@example.edu", uuid.NewString()))
	allocID := newMappedAllocation(t, svc, pi)

	cr, err := svc.CreateComputeAllocationChangeRequest(ctx(), &models.ComputeAllocationChangeRequest{
		ComputeAllocationID: allocID, RequesterID: pi, RequestedSUAmount: 1500, RequestedStatus: models.ComputeAllocationActive, Reason: "more compute",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := svc.UpdateComputeAllocationChangeRequest(ctx(), &models.ComputeAllocationChangeRequest{ID: cr.ID, ChangeStatus: "APPROVED", ApproverID: pi})
	if err != nil {
		t.Fatalf("approve: %v", err)
	}
	if got.RequestedSUAmount != 1500 || got.RequestedStatus != models.ComputeAllocationActive || got.Reason != "more compute" {
		t.Fatalf("approved request lost its fields: %+v", got)
	}
}

// Make sure approval applies the requested amount and status to the allocation, records the SU change, and publishes the update.
func TestApproveChangeRequestUpdatesAllocation(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	pi := seedUser(t, database, fmt.Sprintf("cr-%s@example.edu", uuid.NewString()))
	allocID := newMappedAllocation(t, svc, pi)
	svc.EventBus().SubscribeComputeAllocationUpdated("test-subscriber", func(context.Context, models.ComputeAllocation) error { return nil })

	cr, err := svc.CreateComputeAllocationChangeRequest(ctx(), &models.ComputeAllocationChangeRequest{
		ComputeAllocationID: allocID, RequesterID: pi, RequestedSUAmount: 1200, RequestedStatus: models.ComputeAllocationInactive, Reason: "more compute",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if _, err := svc.UpdateComputeAllocationChangeRequest(ctx(), &models.ComputeAllocationChangeRequest{ID: cr.ID, ChangeStatus: "APPROVED", ApproverID: pi}); err != nil {
		t.Fatalf("approve: %v", err)
	}
	alloc, err := svc.GetComputeAllocation(ctx(), allocID)
	if err != nil {
		t.Fatalf("get allocation: %v", err)
	}
	if alloc.SUAmount != 1200 || alloc.Status != models.ComputeAllocationInactive {
		t.Fatalf("allocation: got %d %s, want 1200 INACTIVE", alloc.SUAmount, alloc.Status)
	}
	if n := countRows(t, database, "SELECT COUNT(*) FROM compute_allocation_resource_mapping_diffs WHERE diff_type = 'CHANGE_REQUEST_APPROVED' AND su_amount_delta = 200"); n != 1 {
		t.Fatalf("approval diffs of +200 SUs: got %d, want 1", n)
	}
	if n := countRows(t, database, "SELECT COUNT(*) FROM events WHERE event_type = 'compute_allocation::update'"); n != 1 {
		t.Fatalf("allocation update events: got %d, want 1", n)
	}
}

// newMappedAllocation creates an allocation with one resource mapped at 1000 SUs, active now.
func newMappedAllocation(t *testing.T, svc *Service, piID string) string {
	t.Helper()
	clusterID, allocID := newClusterAllocation(t, svc, piID)
	res, err := svc.CreateComputeClusterResource(ctx(), &models.ComputeClusterResource{Name: "cr-" + uuid.NewString()[:8], ResourceType: "slurm", ComputeClusterID: clusterID})
	if err != nil {
		t.Fatalf("create resource: %v", err)
	}
	if _, err := svc.AttachResourceToAllocation(ctx(), allocID, res.ID, 1000, time.Now().AddDate(0, 0, -1), time.Now().AddDate(0, 1, 0)); err != nil {
		t.Fatalf("attach resource: %v", err)
	}
	return allocID
}

func TestChangeRequestIsDecidedOnce(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	pi := seedUser(t, database, fmt.Sprintf("cr-%s@example.edu", uuid.NewString()))
	allocID := newMappedAllocation(t, svc, pi)
	cr, err := svc.CreateComputeAllocationChangeRequest(ctx(), &models.ComputeAllocationChangeRequest{
		ComputeAllocationID: allocID, RequesterID: pi, RequestedSUAmount: 1500, RequestedStatus: models.ComputeAllocationActive, Reason: "more compute",
	})
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	var applied atomic.Int32
	var wg sync.WaitGroup
	for range 5 {
		wg.Go(func() {
			if _, err := svc.UpdateComputeAllocationChangeRequest(ctx(), &models.ComputeAllocationChangeRequest{ID: cr.ID, ChangeStatus: "APPROVED"}); err == nil {
				applied.Add(1)
			}
		})
	}
	wg.Wait()
	if n := applied.Load(); n != 1 {
		t.Fatalf("approvals applied: got %d, want 1", n)
	}
	var diffs int
	if err := database.Get(&diffs, "SELECT COUNT(*) FROM compute_allocation_resource_mapping_diffs d JOIN compute_allocation_resource_mappings m ON m.id = d.compute_allocation_resource_mapping_id WHERE m.compute_allocation_id = $1 AND d.diff_type = 'CHANGE_REQUEST_APPROVED'", allocID); err != nil || diffs != 1 {
		t.Fatalf("approval diffs: got %d (%v), want 1", diffs, err)
	}
}
