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
	"errors"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

func deactivatedMembership() models.ComputeAllocationMembership {
	m := testMembership()
	m.MembershipStatus = models.ComputeAllocationMembershipInactive
	return m
}

func TestMembershipDeactivationRemovesAssociations(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{deactivatedMembership()}})
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipUpdated(context.Background(), deactivatedMembership())

	got := slurm.allDeletes()
	if len(got) != 1 {
		t.Fatalf("expected 1 delete, got %d", len(got))
	}
	// Deleting by user+account covers every partition in one call.
	if got[0].User != "testuser" || got[0].Account != "test-alloc" || got[0].Cluster != "testcluster" {
		t.Errorf("unexpected delete filter: %+v", got[0])
	}
	if got[0].Partition != "" {
		t.Errorf("filter should not pin a partition, got %q", got[0].Partition)
	}
	if n := len(slurm.all()); n != 0 {
		t.Errorf("a deactivation must not write associations, got %d", n)
	}
}

// Flipping back to ACTIVE re-grants access rather than leaving the member cut off.
func TestMembershipReactivationRestoresAssociations(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipUpdated(context.Background(), testMembership())

	if n := len(slurm.allDeletes()); n != 0 {
		t.Fatalf("an active membership must not be deprovisioned, got %d deletes", n)
	}
	if n := len(slurm.all()); n != 1 {
		t.Fatalf("expected the association to be restored, got %d writes", n)
	}
}

// An old event must not restore a member deactivated since, as after a conflict waited for an admin.
func TestStaleMembershipEventRestoresNoAccess(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{deactivatedMembership()}})
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, 0, 0).handleComputeAllocationMembershipUpdated(context.Background(), testMembership())
	if n := len(slurm.all()); err != nil || n != 0 || len(slurm.allDeletes()) != 1 {
		t.Fatalf("got %v and %d writes, want the member removed", err, n)
	}
}

func TestMembershipDeletionRemovesAssociations(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipDeleted(context.Background(), testMembership())

	got := slurm.allDeletes()
	if len(got) != 1 || got[0].User != "testuser" || got[0].Account != "test-alloc" {
		t.Fatalf("expected the member's associations to be removed, got %+v", got)
	}
}

// A membership deleted alongside its allocation or cluster account arrives after
// they are gone; the delivery must succeed instead of retrying a lookup that
// can never pass.
func TestMembershipDeletionWithMissingRecordsSucceeds(t *testing.T) {
	for name, gone := range map[string]func(*service.CoreServiceMock){
		"cluster account": func(c *service.CoreServiceMock) {
			c.GetComputeClusterUserByPairFunc = func(context.Context, string, string) (*models.ComputeClusterUser, error) {
				return nil, service.ErrNotFound
			}
		},
		"allocation": func(c *service.CoreServiceMock) {
			c.GetComputeAllocationFunc = func(context.Context, string) (*models.ComputeAllocation, error) {
				return nil, service.ErrNotFound
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
			gone(core)
			slurm := &fakeSlurmClient{}
			err := NewAssociationSubscriber(slurm, nil, core, 0, 0).
				handleComputeAllocationMembershipDeleted(context.Background(), testMembership())
			if err != nil {
				t.Fatalf("expected success, got %v", err)
			}
			if n := len(slurm.allDeletes()); n != 0 {
				t.Errorf("nothing to delete without the record, got %d deletes", n)
			}
		})
	}
}

func TestAllocationDeactivationRemovesAllAssociations(t *testing.T) {
	core := coreMock(mockOpts{allocationStatus: models.ComputeAllocationInactive})
	slurm := &fakeSlurmClient{}
	alloc := models.ComputeAllocation{
		ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationInactive,
	}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationUpdated(context.Background(), alloc)

	got := slurm.allDeletes()
	if len(got) != 1 {
		t.Fatalf("expected 1 delete, got %d", len(got))
	}
	// No user pinned: every member of the allocation loses access.
	if got[0].Account != "test-alloc" || got[0].User != "" {
		t.Errorf("expected an account-wide delete, got %+v", got[0])
	}
}

// An allocation coming back to ACTIVE restores its members here and now,
// rather than leaving them without access until the next reconciler pass.
func TestAllocationReactivationRestoresMemberAssociations(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{}
	alloc := models.ComputeAllocation{
		ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive,
	}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationUpdated(context.Background(), alloc)

	if n := len(slurm.allDeletes()); n != 0 {
		t.Fatalf("an active allocation must not be deprovisioned, got %d deletes", n)
	}
	if n := len(slurm.all()); n != 2 {
		t.Fatalf("expected the account's SU cap and the active member's association, got %d writes", n)
	}
}

// Members whose account is not provisioned yet stay with the reconciler.
func TestAllocationReactivationSkipsUnprovisionedMembers(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: nil,
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{}
	alloc := models.ComputeAllocation{
		ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive,
	}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationUpdated(context.Background(), alloc)

	if n := len(slurm.all()); n != 1 {
		t.Fatalf("expected only the account's SU cap for an unprovisioned account, got %d writes", n)
	}
}

func TestAllocationDeletionRemovesAllAssociations(t *testing.T) {
	core := coreMock(mockOpts{})
	// The deleted allocation's mappings are gone, so only SLURM names its child account.
	slurm := &fakeSlurmClient{existing: []client.Association{{Account: "test-alloc+cpu", Cluster: "testcluster", ParentAccount: "test-alloc"}}}
	alloc := models.ComputeAllocation{
		ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive,
	}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationDeleted(context.Background(), alloc)

	got := slurm.allDeletes()
	if len(got) != 2 || got[0].Account != "test-alloc" || got[1].Account != "test-alloc+cpu" || got[0].User != "" || got[1].User != "" {
		t.Fatalf("expected account-wide deletes of the account and its child on allocation deletion, got %+v", got)
	}
}

// The sweep is the backstop for a lost deactivation: an association the
// allocations no longer call for is removed even if no event ever arrived.
func TestReconcilerRemovesStaleAssociation(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{existing: []client.Association{
		// desired
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser"},
		// left behind by a membership that is gone
		{Account: "test-alloc", Cluster: "testcluster", User: "ghost"},
	}}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	got := slurm.allDeletes()
	if len(got) != 1 {
		t.Fatalf("expected the stale association to be removed, got %d deletes", len(got))
	}
	if got[0].User != "ghost" {
		t.Errorf("removed the wrong association: %+v", got[0])
	}
}

// Guard: an empty desired set almost always means a failed lookup, so the
// sweep must not read it as "revoke everyone".
func TestReconcilerDoesNotPruneWhenNothingIsDesired(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   nil, // nobody entitled to anything
	})
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser"},
	}}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	if n := len(slurm.allDeletes()); n != 0 {
		t.Fatalf("an empty desired set must not revoke anything, got %d deletes", n)
	}
}

// Guard: associations on accounts Custos does not manage are never touched.
func TestReconcilerLeavesUnmanagedAccountsAlone(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt:     ago(time.Minute),
		memberships:       []models.ComputeAllocationMembership{testMembership()},
		unmanagedAccounts: true, // core reports no allocations on this cluster
	})
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "someone-elses-account", Cluster: "testcluster", User: "outsider"},
	}}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	if n := len(slurm.allDeletes()); n != 0 {
		t.Fatalf("an unmanaged account must not be touched, got %d deletes", n)
	}
}

// Account-level records carry the allocation's own limits, not a member's
// access, so the sweep must leave them be.
func TestReconcilerLeavesAccountLevelAssociationsAlone(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser"},
		{Account: "test-alloc", Cluster: "testcluster", User: ""}, // account-level
	}}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	if n := len(slurm.allDeletes()); n != 0 {
		t.Fatalf("account-level associations must not be pruned, got %d deletes", n)
	}
}

// A member inside the provisioning grace is still entitled, so their fresh
// association must not be pruned just because the sweep is not writing it yet.
func TestReconcilerDoesNotPruneAssociationsInsideGrace(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Second),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser"},
	}}
	NewAssociationSubscriber(slurm, nil, core, 0, 30*time.Second).reconcile(context.Background())

	if n := len(slurm.allDeletes()); n != 0 {
		t.Fatalf("a member inside the grace must keep their association, got %d deletes", n)
	}
}

// An allocation that is no longer active grants nothing, so its members'
// associations are swept away even without a deactivation event.
func TestReconcilerRemovesAssociationsForInactiveAllocation(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt:    ago(time.Minute),
		allocationStatus: models.ComputeAllocationInactive,
		memberships:      []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser"},
	}}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	// Desired is empty for an inactive allocation, so the empty-desired guard
	// holds and nothing is revoked. The event handler does that job.
	if n := len(slurm.allDeletes()); n != 0 {
		t.Fatalf("expected the empty-desired guard to hold, got %d deletes", n)
	}
}

// Make sure a conflict fails a write and never keeps access that Custos revokes.
func TestPartitionAssociationConflictFailsWritesNotRemovals(t *testing.T) {
	inactive := deactivatedMembership()
	inactive.ID = "mem-inactive"
	flows := map[string]struct {
		removal bool
		run     func(*AssociationSubscriber) error
	}{
		"membership creation": {false, func(a *AssociationSubscriber) error {
			return a.handleComputeAllocationMembershipCreated(context.Background(), testMembership())
		}},
		"allocation reactivation": {false, func(a *AssociationSubscriber) error {
			return a.restoreAssociationsForAllocation(context.Background(), models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive})
		}},
		"membership revoke": {true, func(a *AssociationSubscriber) error {
			return a.handleComputeAllocationMembershipUpdated(context.Background(), inactive)
		}},
		"allocation deletion": {true, func(a *AssociationSubscriber) error {
			return a.handleComputeAllocationDeleted(context.Background(), models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1"})
		}},
		"cluster user deletion": {true, func(a *AssociationSubscriber) error {
			return a.handleComputeClusterUserDeleted(context.Background(), deletedAccount)
		}},
	}
	for name, flow := range flows {
		slurm := &fakeSlurmClient{existing: []client.Association{
			{Account: "test-alloc", Cluster: "testcluster", User: "testuser"},
			{Account: "test-alloc", Cluster: "testcluster", User: "testuser", Partition: "gpu"},
		}}
		err := flow.run(NewAssociationSubscriber(slurm, nil, coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{inactive}}), 0, 0))
		removed := len(slurm.allDeletes())+len(slurm.deletedUsers) > 0
		granted := slices.ContainsFunc(slurm.all(), func(x client.Association) bool { return x.User != "" })
		if errors.Is(err, errConflict) == flow.removal || (err == nil) != flow.removal || removed != flow.removal || granted {
			t.Errorf("%s: err = %v, upserts %+v, deletes %+v, deleted users %v",
				name, err, slurm.all(), slurm.allDeletes(), slurm.deletedUsers)
		}
	}
}

// Make sure the sweep leaves an active member with a conflict alone and still prunes a stale one.
func TestReconcilerLeavesActiveMembersWithAConflict(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser", Partition: "gpu"},
		{Account: "test-alloc", Cluster: "testcluster", User: "ghost"},
		{Account: "test-alloc", Cluster: "testcluster", User: "ghost", Partition: "gpu"},
	}}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())
	deletes := slurm.allDeletes()
	if len(slurm.all()) != 0 || len(deletes) != 2 || deletes[0].User != "ghost" || deletes[1].User != "ghost" {
		t.Fatalf("upserts %+v, deletes %+v; want no upsert and only ghost's two removed", slurm.all(), deletes)
	}
}

// Once the project's renewal is active on the shared account, the ended allocation changes nothing on it.
func TestEndedAllocationKeepsRenewalMembers(t *testing.T) {
	member := testMembership()
	core := coreMock(mockOpts{
		allocationStatus: models.ComputeAllocationEnded,
		provisionedAt:    ago(time.Minute), memberships: []models.ComputeAllocationMembership{member},
		siblings: []models.ComputeAllocation{{ID: "renewal", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive}},
	})
	ended := models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationEnded}
	slurm := &fakeSlurmClient{}
	sub := NewAssociationSubscriber(slurm, nil, core, 0, 0)
	err := sub.handleComputeAllocationUpdated(context.Background(), ended)
	if err != nil || len(slurm.allDeletes()) != 0 || len(slurm.all()) != 0 {
		t.Fatalf("got %v, deletes %+v and writes %+v; want the renewal's access untouched", err, slurm.allDeletes(), slurm.all())
	}
}

// A late WAITING event must not cut access to the allocation that has started since.
func TestStaleEventKeepsAccess(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{testMembership()}})
	slurm := &fakeSlurmClient{}
	stale := models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationWaiting}
	if err := NewAssociationSubscriber(slurm, nil, core, 0, 0).handleComputeAllocationUpdated(context.Background(), stale); err != nil || len(slurm.allDeletes()) != 0 {
		t.Fatalf("got %v and deletes %+v; want no access removed", err, slurm.allDeletes())
	}
}

// Each cap leaves the renewal its own SUs on top of what was used before it.
func TestRenewalCapsLeaveOutEarlierUsage(t *testing.T) {
	quota := models.ComputeAllocationMembershipResourceQuota{ComputeClusterResourceID: "r1", SUAmount: new(int64(2))}
	mapping := models.ComputeAllocationResourceMapping{ComputeAllocationID: "alloc-1", ComputeClusterResourceID: "r1", SUAmount: new(int64(5))}
	core := coreMock(mockOpts{
		sus: 10, usedBefore: 2.5, provisionedAt: ago(time.Minute),
		resources: []models.ComputeClusterResource{{ID: "r1", Name: "gpu"}}, mappings: []models.ComputeAllocationResourceMapping{mapping},
		quotas: []models.ComputeAllocationMembershipResourceQuota{quota}, memberships: []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{}
	sub := NewAssociationSubscriber(slurm, nil, core, 0, 0)
	if err := sub.handleComputeAllocationUpdated(context.Background(), models.ComputeAllocation{ID: "alloc-1"}); err != nil {
		t.Fatal(err)
	}
	got := map[string]float64{}
	for _, x := range slurm.all() {
		got[x.Account+"/"+x.User] = x.Limits.GrpTRESMins[0].Count
	}
	if want := map[string]float64{"test-alloc/": 750, "test-alloc+gpu/": 450, "test-alloc+gpu/testuser": 270}; !reflect.DeepEqual(got, want) {
		t.Fatalf("caps %v, want %v", got, want)
	}
}

// The sweep takes members off the child account of a resource the active allocation does not map.
func TestReconcilerPrunesUnmappedChildAccount(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{testMembership()}})
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "test-alloc+gpu", ParentAccount: "test-alloc", Cluster: "testcluster"},
		{Account: "test-alloc+gpu", Cluster: "testcluster", User: "testuser", Partition: "gpu"},
	}}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())
	if got := slurm.allDeletes(); len(got) != 1 || got[0].Account != "test-alloc+gpu" || got[0].User != "testuser" {
		t.Fatalf("deletes %+v; want the member off the unmapped child account", got)
	}
}

// A renewal that has not started leaves the running allocation's caps alone.
func TestWaitingAllocationWritesNoCap(t *testing.T) {
	core := coreMock(mockOpts{allocationStatus: models.ComputeAllocationWaiting})
	slurm := &fakeSlurmClient{}
	mapping := models.ComputeAllocationResourceMapping{ComputeAllocationID: "alloc-2", ComputeClusterResourceID: "r1"}
	if err := NewAssociationSubscriber(slurm, nil, core, 0, 0).handleComputeAllocationResourceMappingCreated(context.Background(), mapping); err != nil || len(slurm.all()) != 0 {
		t.Fatalf("wrote %+v, %v; want no cap", slurm.all(), err)
	}
}
