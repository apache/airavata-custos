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

//go:build integration

package service

import (
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/apache/airavata-custos/pkg/models"
)

// Days are relative to today. The past allocation ends on the day pastEnd and the renewal starts on renewalStart.
func TestOneAllocationIsActiveAtATime(t *testing.T) {
	const (
		waiting, active, ended, inactive = models.ComputeAllocationWaiting, models.ComputeAllocationActive, models.ComputeAllocationEnded, models.ComputeAllocationInactive
		past, renewal                    = "past", "renewal"
	)
	for _, tc := range []struct {
		name                  string
		pastEnd, renewalStart int
		turnedOff             bool
		conflict              bool
		keep                  string
		wantPast, wantRenewal models.ComputeAllocationStatus
		pastEnds              int // The past one's last day once decided.
		renewalStarts         int // The renewal's first day once decided.
	}{
		{name: "the last day still counts", pastEnd: 0, renewalStart: 1, wantPast: active, wantRenewal: waiting, pastEnds: 0, renewalStarts: 1},
		{name: "the renewal starts the day after", pastEnd: -1, renewalStart: 0, wantPast: ended, wantRenewal: active, pastEnds: -1, renewalStarts: 0},
		{name: "a gap leaves none active", pastEnd: -1, renewalStart: 5, wantPast: ended, wantRenewal: waiting, pastEnds: -1, renewalStarts: 5},
		{name: "sharing one day conflicts", pastEnd: 5, renewalStart: 5, conflict: true, wantPast: active, wantRenewal: waiting, pastEnds: 5, renewalStarts: 5},
		{name: "keep the past one", pastEnd: 5, renewalStart: 2, conflict: true, keep: past, wantPast: active, wantRenewal: waiting, pastEnds: 5, renewalStarts: 6},
		{name: "keep the renewal", pastEnd: 5, renewalStart: 2, conflict: true, keep: renewal, wantPast: active, wantRenewal: waiting, pastEnds: 1, renewalStarts: 2},
		{name: "keep the renewal late", pastEnd: 5, renewalStart: -3, conflict: true, keep: renewal, wantPast: ended, wantRenewal: active, pastEnds: -1, renewalStarts: 0},
		{name: "turned off early", pastEnd: 5, renewalStart: 6, turnedOff: true, conflict: true, wantPast: inactive, wantRenewal: waiting, pastEnds: 5, renewalStarts: 6},
		{name: "turned off early, keep the past one before a gap", pastEnd: 5, renewalStart: 20, turnedOff: true, conflict: true, keep: past, wantPast: active, wantRenewal: waiting, pastEnds: 5, renewalStarts: 20},
		{name: "turned off early, keep the renewal", pastEnd: 5, renewalStart: 6, turnedOff: true, conflict: true, keep: renewal, wantPast: ended, wantRenewal: waiting, pastEnds: 0, renewalStarts: 6},
	} {
		t.Run(tc.name, func(t *testing.T) {
			database := setupTestDB(t)
			svc := newTestService(database)
			cluster := newStorageCluster(t, svc, homeProjectMember)
			today := utcDay(nowUTC())
			first := newStorageAllocation(t, svc, database, cluster.ID, "", active)
			if err := svc.MarkComputeAllocationGroupProvisioned(ctx(), first.ID); err != nil {
				t.Fatalf("provision group: %v", err)
			}
			next, err := svc.CreateComputeAllocation(ctx(), &models.ComputeAllocation{ProjectID: first.ProjectID, ComputeClusterID: cluster.ID,
				StartTime: today.AddDate(2, 0, 0), EndTime: today.AddDate(3, 0, 0)})
			if err != nil {
				t.Fatalf("create renewal: %v", err)
			}
			if *next.PosixGroup != *first.PosixGroup {
				t.Fatalf("the renewal has group %s, want the project's %s", *next.PosixGroup, *first.PosixGroup)
			}
			if tc.turnedOff {
				first.Status = inactive
				if err := svc.UpdateComputeAllocation(ctx(), first); err != nil {
					t.Fatalf("turn off: %v", err)
				}
			}
			if _, err := svc.CreateComputeAllocationMembership(ctx(), &models.ComputeAllocationMembership{ComputeAllocationID: first.ID, UserID: seedUser(t, database, uuid.NewString()+"@example.edu")}); err != nil {
				t.Fatalf("add member: %v", err)
			}
			// Time passes.
			database.MustExec(`UPDATE compute_allocation_memberships SET end_time = $1`, today.AddDate(0, 0, tc.pastEnd))
			database.MustExec(`UPDATE compute_allocations SET start_time = $1, end_time = $2 WHERE id = $3`, today.AddDate(-1, 0, 0), today.AddDate(0, 0, tc.pastEnd), first.ID)
			database.MustExec(`UPDATE compute_allocations SET start_time = $1, end_time = $2 WHERE id = $3`, today.AddDate(0, 0, tc.renewalStart), today.AddDate(1, 0, 0), next.ID)
			if err := svc.settleDueAllocations(ctx()); err != nil {
				t.Fatalf("settle: %v", err)
			}
			read := func(id string) *models.ComputeAllocation {
				a, err := svc.GetComputeAllocation(ctx(), id)
				if err != nil {
					t.Fatalf("read: %v", err)
				}
				return a
			}
			if got := read(next.ID).ConflictsWith; (got != nil) != tc.conflict || got != nil && *got != first.ID {
				t.Fatalf("conflicts_with: got %v, want a conflict: %v", got, tc.conflict)
			}
			if tc.keep != "" {
				if _, err := svc.ResolveAllocationConflict(ctx(), next.ID, map[string]string{past: first.ID, renewal: next.ID}[tc.keep]); err != nil {
					t.Fatalf("resolve: %v", err)
				}
			}
			gotPast, gotRenewal := read(first.ID), read(next.ID)
			if gotPast.Status != tc.wantPast || gotRenewal.Status != tc.wantRenewal {
				t.Fatalf("statuses: got %s and %s, want %s and %s", gotPast.Status, gotRenewal.Status, tc.wantPast, tc.wantRenewal)
			}
			end, start := gotPast.EndTime, gotRenewal.StartTime
			if days := func(at time.Time) int { return int(at.Sub(today).Hours() / 24) }; days(end) != tc.pastEnds || days(start) != tc.renewalStarts {
				t.Fatalf("got the past one ending on day %d and the renewal starting on day %d, want %d and %d", days(end), days(start), tc.pastEnds, tc.renewalStarts)
			}
			if tc.keep != "" && gotRenewal.ConflictsWith != nil {
				t.Fatalf("the decision left a conflict with %s", *gotRenewal.ConflictsWith)
			}
			var memberEnd time.Time
			if err := database.Get(&memberEnd, `SELECT end_time FROM compute_allocation_memberships WHERE compute_allocation_id = $1`, first.ID); err != nil || tc.keep != "" && !memberEnd.Equal(gotPast.EndTime) {
				t.Fatalf("the past one's member ends %s, %v; want %s", memberEnd, err, gotPast.EndTime)
			}
			var status string
			if err := database.Get(&status, `SELECT status FROM storages WHERE project_id = $1`, first.ProjectID); err != nil {
				t.Fatalf("read project storage: %v", err)
			}
			if status != "active" {
				t.Fatalf("project storage is %s", status)
			}
		})
	}
}

// An allocation turned off long ago must not hold back renewals once another has run since.
func TestOldInactiveAllocationDoesNotConflict(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	cluster := newStorageCluster(t, svc, homeProjectMember)
	today := utcDay(nowUTC())
	old := newStorageAllocation(t, svc, database, cluster.ID, "", models.ComputeAllocationInactive)
	setPeriod := `UPDATE compute_allocations SET status = $1, start_time = $2, end_time = $3 WHERE id = $4`
	database.MustExec(setPeriod, models.ComputeAllocationInactive, today.AddDate(-3, 0, 0), today.AddDate(-2, 0, 0), old.ID)
	renew := func() *models.ComputeAllocation {
		a, err := svc.CreateComputeAllocation(ctx(), &models.ComputeAllocation{ProjectID: old.ProjectID, ComputeClusterID: cluster.ID, StartTime: today, EndTime: today.AddDate(1, 0, 0)})
		if err != nil {
			t.Fatalf("renew: %v", err)
		}
		return a
	}
	first := renew()
	if first.Status != models.ComputeAllocationWaiting || first.ConflictsWith == nil {
		t.Fatalf("got %+v, want it to wait for a decision", first)
	}
	database.MustExec(setPeriod, models.ComputeAllocationEnded, today.AddDate(-1, 0, 0), today.AddDate(0, 0, -1), first.ID)
	if second := renew(); second.Status != models.ComputeAllocationActive {
		t.Fatalf("got %+v, want it active", second)
	}
}
