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

package subscribers

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/applied"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// Make sure a member's conflict pauses the allocation update that restores its association, and a resolution wins
// only the conflict the admin saw, as it was shown.
func TestAllocationUpdatePausesOnMemberConflictUntilResolved(t *testing.T) {
	member := models.ConflictDiff{Property: "testcluster/test-alloc/testuser GrpTRES cpu", Endpoint: "8"}
	for name, tc := range map[string]struct {
		shown    models.ConflictDiffs
		conflict bool
	}{
		"not resolved":  {conflict: true},
		"shown":         {shown: models.ConflictDiffs{member}},
		"changed since": {shown: models.ConflictDiffs{{Property: member.Property, Endpoint: "6"}}, conflict: true},
	} {
		t.Run(name, func(t *testing.T) {
			core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{testMembership()}})
			stored := &fakeAppliedStore{applied: map[string]map[string]string{"test-alloc/testuser": {"GrpTRES cpu": "4"}}}
			slurm := &fakeSlurmClient{existing: []client.Association{{Account: "test-alloc", Cluster: "testcluster", User: "testuser",
				Limits: client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 8}}}}}}

			ctx := events.WithDelivery(context.Background(), models.EventDelivery{ID: "update", Resolution: models.CustosWins, Conflict: tc.shown})
			subscriber := NewAssociationSubscriber(slurm, nil, core, 0, 0)
			subscriber.AppliedStore = stored
			err := subscriber.handleComputeAllocationUpdated(ctx,
				models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive})

			conflict, _ := errors.AsType[*events.ConflictError](err)
			memberWritten := slices.ContainsFunc(slurm.all(), func(a client.Association) bool { return a.User != "" })
			if tc.conflict != (conflict != nil) || tc.conflict == memberWritten {
				t.Fatalf("err = %v, writes = %+v, want conflict %v", err, slurm.all(), tc.conflict)
			}
		})
	}
}

// Make sure one SLURM change raises one paused delivery whether the sweep or an event finds it first: the sweep
// publishes it once, the other delivery leaves it, the owner's re-run pauses again, and a change after Custos wins
// raises again.
func TestMemberConflictPausesOneDelivery(t *testing.T) {
	for name, sweepFirst := range map[string]bool{"sweep first": true, "event first": false} {
		t.Run(name, func(t *testing.T) {
			core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{testMembership()}})
			stored := &fakeAppliedStore{applied: map[string]map[string]string{"test-alloc/testuser": {"GrpTRES cpu": "4"}}}
			slurm := &fakeSlurmClient{existing: []client.Association{{Account: "test-alloc", Cluster: "testcluster", User: "testuser",
				Limits: client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 8}}}}}}
			subscriber := NewAssociationSubscriber(slurm, nil, core, 0, 0)
			subscriber.AppliedStore = stored
			conflictDelivery := events.WithDelivery(context.Background(), models.EventDelivery{ID: "conflict-delivery"})
			updateDelivery := events.WithDelivery(context.Background(), models.EventDelivery{ID: "update-delivery"})
			sweep := func() {
				subscriber.reconcile(context.Background())
				subscriber.reconcile(context.Background())
			}
			update := func(ctx context.Context) error {
				return subscriber.handleComputeAllocationMembershipUpdated(ctx, testMembership())
			}
			raised := func(ctx context.Context) error {
				return subscriber.handleMembershipConflict(ctx, events.Event{}, json.RawMessage(`"mem-1"`))
			}

			owner, ownerCtx, other, otherCtx := update, updateDelivery, raised, conflictDelivery
			if sweepFirst {
				sweep()
				owner, ownerCtx, other, otherCtx = raised, conflictDelivery, update, updateDelivery
			}
			paused, _ := errors.AsType[*events.ConflictError](owner(ownerCtx))
			if err := other(otherCtx); paused == nil || err != nil {
				t.Fatalf("owner paused = %v, other err = %v, want the owner paused and the other done", paused, err)
			}
			sweep()
			if _, ok := errors.AsType[*events.ConflictError](owner(ownerCtx)); !ok || len(slurm.all()) != 0 || stored.published != map[bool]int{true: 1}[sweepFirst] {
				t.Fatalf("re-run paused = %v, writes = %+v, published = %d, want one paused delivery and no write", ok, slurm.all(), stored.published)
			}

			if err := owner(events.WithDelivery(ownerCtx, models.EventDelivery{ID: events.DeliveryID(ownerCtx), Resolution: models.CustosWins, Conflict: paused.Diffs})); err != nil || len(slurm.all()) != 1 {
				t.Fatalf("Custos wins err = %v, writes = %+v, want one write", err, slurm.all())
			}
			slurm.existing[0].Limits.GrpTRES[0].Count = 16
			sweep()
			if want := map[bool]int{true: 2, false: 1}[sweepFirst]; len(slurm.all()) != 1 || stored.published != want {
				t.Fatalf("writes = %+v, published = %d, want no further write and %d publishes", slurm.all(), stored.published, want)
			}

			// SLURM holding Custos's limits again leaves the conflict to the paused delivery, whose re-run ends it.
			raised(conflictDelivery)
			slurm.existing = []client.Association{{Account: "test-alloc", Cluster: "testcluster", User: "testuser"}, {Account: noAllocation, Cluster: "testcluster", User: "testuser"}}
			sweep()
			if held := len(stored.raisedBy); held != 1 {
				t.Fatalf("%d conflicts held after the sweep, want the delivery's", held)
			}
			if err := raised(conflictDelivery); err != nil || len(stored.raisedBy) != 0 {
				t.Fatalf("owner's re-run = %v, raised by %v, want no conflict", err, stored.raisedBy)
			}
		})
	}
}

// Make sure a member's changed associations pause as one delivery, even when the sweep raised each of them.
func TestMemberConflictsPauseTogether(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{testMembership()},
		resources: []models.ComputeClusterResource{{ID: "r1", Name: "cpu"}, {ID: "r2", Name: "gpu"}},
		quotas:    []models.ComputeAllocationMembershipResourceQuota{{ComputeClusterResourceID: "r1"}, {ComputeClusterResourceID: "r2"}}})
	stored, slurm := &fakeAppliedStore{applied: map[string]map[string]string{}}, &fakeSlurmClient{}
	for _, partition := range []string{"cpu", "gpu"} {
		stored.applied["test-alloc+"+partition+"/testuser"] = map[string]string{}
		slurm.existing = append(slurm.existing, client.Association{Account: "test-alloc+" + partition, Cluster: "testcluster", User: "testuser", Partition: partition,
			Limits: client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 8}}}})
	}
	subscriber := NewAssociationSubscriber(slurm, nil, core, 0, 0)
	subscriber.AppliedStore = stored
	subscriber.reconcile(context.Background())
	update := func(delivery string) error {
		return subscriber.handleComputeAllocationMembershipUpdated(events.WithDelivery(context.Background(), models.EventDelivery{ID: delivery}), testMembership())
	}
	conflict, _ := errors.AsType[*events.ConflictError](update("first"))
	if err := update("second"); stored.published != 2 || conflict == nil || len(conflict.Diffs) != 2 || err != nil {
		t.Fatalf("published %d, paused %+v, second %v; want both conflicts paused by the first delivery", stored.published, conflict, err)
	}
}

// fakeAppliedStore keeps applied association state and who raised each conflict by account/user, and counts publishes.
type fakeAppliedStore struct {
	applied   map[string]map[string]string
	raisedBy  map[string]string
	published int
}

func (f *fakeAppliedStore) Association(_ context.Context, _, account, user string) (map[string]string, error) {
	return f.applied[account+"/"+user], nil
}

func (f *fakeAppliedStore) SetAssociation(_ context.Context, _, account, user string, state map[string]string, keepHeld bool) error {
	if held := f.raisedBy[account+"/"+user]; keepHeld && held != "" && held != applied.Sweep {
		return nil
	}
	if f.applied == nil {
		f.applied = map[string]map[string]string{}
	}
	f.applied[account+"/"+user] = state
	delete(f.raisedBy, account+"/"+user)
	return nil
}

func (f *fakeAppliedStore) RaiseConflict(_ context.Context, _, account, user, by string, publish func(*sql.Tx) error) (bool, error) {
	key := account + "/" + user
	if held := f.raisedBy[key]; held != "" && (by == applied.Sweep || (held != applied.Sweep && held != by)) {
		return false, nil
	}
	if f.raisedBy == nil {
		f.raisedBy = map[string]string{}
	}
	f.raisedBy[key] = by
	if publish != nil {
		f.published++
	}
	return true, nil
}

// Make sure a conflict on one membership still lets the provision event write the user's other memberships, then pauses.
func TestProvisionEventWritesPastAConflict(t *testing.T) {
	other := testMembership()
	other.ID, other.ComputeAllocationID = "mem-2", "alloc-2"
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{testMembership(), other}})
	core.GetComputeAllocationFunc = func(_ context.Context, id string) (*models.ComputeAllocation, error) {
		return &models.ComputeAllocation{ID: id, Name: map[string]string{"alloc-1": "test-alloc", "alloc-2": "other-alloc"}[id],
			ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive}, nil
	}
	stored := &fakeAppliedStore{applied: map[string]map[string]string{"test-alloc/testuser": {"GrpTRES cpu": "4"}}}
	slurm := &fakeSlurmClient{existing: []client.Association{{Account: "test-alloc", Cluster: "testcluster", User: "testuser",
		Limits: client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 8}}}}}}
	subscriber := NewAssociationSubscriber(slurm, nil, core, 0, 0)
	subscriber.AppliedStore = stored

	err := subscriber.handleComputeClusterUserProvisioned(events.WithDelivery(context.Background(), models.EventDelivery{ID: "provision"}),
		models.ComputeClusterUser{ID: "csu-1", ComputeClusterID: "cluster-1", UserID: "user-1", ProvisionedAt: ago(time.Minute)})
	writes := slurm.all()
	if _, ok := errors.AsType[*events.ConflictError](err); !ok || len(writes) != 1 || writes[0].Account != "other-alloc" {
		t.Fatalf("err = %v, writes = %+v, want a conflict and only other-alloc written", err, writes)
	}
}
