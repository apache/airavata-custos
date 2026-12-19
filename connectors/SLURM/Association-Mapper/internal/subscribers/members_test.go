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
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// init pins the deadlines the server sets from core.call_timeout and core.reconcile_timeout.
func init() { service.CallTimeout, service.ReconcileTimeout = time.Minute, time.Minute }

type fakeSlurmClient struct {
	mu           sync.Mutex
	upserts      []client.Association
	defaults     []string
	deletes      []client.AssocFilter
	existing     []client.Association
	deletedUsers []string
	accounts     []client.Account
}

func (f *fakeSlurmClient) DeleteAssociation(filter client.AssocFilter) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletes = append(f.deletes, filter)
	return nil
}

func (f *fakeSlurmClient) DeleteUser(name string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.deletedUsers = append(f.deletedUsers, name)
	return nil
}

func (f *fakeSlurmClient) allDeletes() []client.AssocFilter {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]client.AssocFilter(nil), f.deletes...)
}

func (f *fakeSlurmClient) ListAssociations(client.AssocFilter) ([]client.Association, error) {
	return f.existing, nil
}

func (f *fakeSlurmClient) CreateAccount(a client.Account, _ string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.accounts = append(f.accounts, a)
	return nil
}

func (f *fakeSlurmClient) SetDefaultAccount(_ context.Context, _, user, account string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.defaults = append(f.defaults, user+"="+account)
	return nil
}

func (f *fakeSlurmClient) UpsertAssociation(a client.Association) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.upserts = append(f.upserts, a)
	return nil
}

func (f *fakeSlurmClient) all() []client.Association {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]client.Association(nil), f.upserts...)
}

type mockOpts struct {
	allocationName    string
	allocationStatus  models.ComputeAllocationStatus
	unmanagedAccounts bool
	provisionedAt     *time.Time
	resources         []models.ComputeClusterResource // Mapped to the allocation; none by default.
	quotas            []models.ComputeAllocationMembershipResourceQuota
	memberships       []models.ComputeAllocationMembership
}

func coreMock(o mockOpts) *service.CoreServiceMock {
	allocStatus := o.allocationStatus
	if allocStatus == "" {
		allocStatus = models.ComputeAllocationActive
	}
	resources := o.resources
	allocName := o.allocationName
	if allocName == "" {
		allocName = "test-alloc"
	}
	return &service.CoreServiceMock{
		GetComputeAllocationFunc: func(ctx context.Context, id string) (*models.ComputeAllocation, error) {
			return &models.ComputeAllocation{ID: id, ProjectOriginatedID: allocName, ComputeClusterID: "cluster-1", Status: allocStatus}, nil
		},
		GetComputeClusterFunc: func(ctx context.Context, id string) (*models.ComputeCluster, error) {
			return &models.ComputeCluster{ID: id, Name: "testcluster"}, nil
		},
		GetUserFunc: func(ctx context.Context, id string) (*models.User, error) {
			return &models.User{ID: id}, nil
		},
		ListResourcesForAllocationFunc: func(ctx context.Context, allocationID string) ([]models.ComputeClusterResource, error) {
			return resources, nil
		},
		GetComputeClusterResourceFunc: func(ctx context.Context, id string) (*models.ComputeClusterResource, error) {
			for _, r := range resources {
				if r.ID == id {
					return &r, nil
				}
			}
			return nil, service.ErrNotFound
		},
		ListQuotasForComputeAllocationMembershipFunc: func(ctx context.Context, membershipID string) ([]models.ComputeAllocationMembershipResourceQuota, error) {
			return o.quotas, nil
		},
		GetComputeClusterUserByPairFunc: func(ctx context.Context, clusterID, userID string) (*models.ComputeClusterUser, error) {
			return &models.ComputeClusterUser{
				ID: "csu-1", ComputeClusterID: clusterID, UserID: userID,
				LocalUsername: "testuser", ProvisionedAt: o.provisionedAt,
			}, nil
		},
		ListComputeAllocationsByClusterFunc: func(ctx context.Context, clusterID string) ([]models.ComputeAllocation, error) {
			if o.unmanagedAccounts {
				return nil, nil
			}
			return []models.ComputeAllocation{
				{ID: "alloc-1", ProjectOriginatedID: allocName, ComputeClusterID: clusterID, Status: allocStatus},
			}, nil
		},
		ListComputeClustersFunc: func(ctx context.Context) ([]models.ComputeCluster, error) {
			return []models.ComputeCluster{{ID: "cluster-1", Name: "testcluster"}}, nil
		},
		ListComputeClusterUsersByClusterFunc: func(ctx context.Context, clusterID string) ([]models.ComputeClusterUser, error) {
			return []models.ComputeClusterUser{{
				ID: "csu-1", ComputeClusterID: clusterID, UserID: "user-1",
				LocalUsername: "testuser", ProvisionedAt: o.provisionedAt,
			}}, nil
		},
		ListComputeAllocationMembershipsForUserFunc: func(ctx context.Context, userID string) ([]models.ComputeAllocationMembership, error) {
			return o.memberships, nil
		},
		ListComputeAllocationMembershipsForAllocationFunc: func(ctx context.Context, allocationID string) ([]store.ComputeAllocationMembershipWithUser, error) {
			out := make([]store.ComputeAllocationMembershipWithUser, 0, len(o.memberships))
			for _, m := range o.memberships {
				out = append(out, store.ComputeAllocationMembershipWithUser{ComputeAllocationMembership: m})
			}
			return out, nil
		},
		CreateAuditEventFunc: func(ctx context.Context, event *models.AuditEvent) (*models.AuditEvent, error) {
			return event, nil
		},
	}
}

func ago(d time.Duration) *time.Time {
	t := time.Now().Add(-d)
	return &t
}

func testMembership() models.ComputeAllocationMembership {
	return models.ComputeAllocationMembership{
		ID: "mem-1", ComputeAllocationID: "alloc-1", UserID: "user-1",
		MembershipStatus: models.ComputeAllocationMembershipActive,
	}
}

// Make sure a member created inactive gets no association and no success audit.
func TestMembershipCreationSkipsInactiveMember(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), deactivatedMembership())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if n := len(slurm.all()); n != 0 {
		t.Fatalf("expected no association for an inactive member, got %d", n)
	}
	if n := len(core.CreateAuditEventCalls()); n != 0 {
		t.Fatalf("expected no audit row for an unwritten association, got %d", n)
	}
}

// Make sure the provision event writes the association a membership was waiting for, once the grace has passed.
func TestProvisionEventWritesWaitingAssociations(t *testing.T) {
	for _, c := range []struct {
		provisioned time.Duration
		writes      int
	}{{time.Second, 0}, {time.Minute, 1}} {
		core := coreMock(mockOpts{provisionedAt: ago(c.provisioned), memberships: []models.ComputeAllocationMembership{testMembership()}})
		slurm := &fakeSlurmClient{}
		csu := models.ComputeClusterUser{ID: "csu-1", ComputeClusterID: "cluster-1", UserID: "user-1", ProvisionedAt: ago(c.provisioned)}
		err := NewAssociationSubscriber(slurm, nil, core, 0, 30*time.Second).handleComputeClusterUserProvisioned(context.Background(), csu)
		if (err == nil) != (c.writes == 1) || len(slurm.all()) != c.writes {
			t.Errorf("provisioned %v ago: err = %v, upserts %+v; want %d writes", c.provisioned, err, slurm.all(), c.writes)
		}
	}
}

func TestMembershipCreationWritesAssociationWhenProvisioned(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}

	got := slurm.all()
	if len(got) != 1 {
		t.Fatalf("expected 1 association, got %d", len(got))
	}
	if got[0].User != "testuser" || got[0].Account != "test-alloc" || got[0].Partition != "" {
		t.Errorf("unexpected association: %+v", got[0])
	}
}

// Make sure the member's default account is the no-allocation one, so no allocation becomes it.
func TestMembershipCreationDefaultsToNoAllocation(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got := strings.Join(slurm.defaults, ","); got != "testuser=none" {
		t.Errorf("defaults = %q, want testuser=none", got)
	}
}

// Make sure the Slurm account is the project's originated_id in lowercase, since the accounting database expects lowercase names.
func TestMembershipCreationLowercasesTheAccount(t *testing.T) {
	core := coreMock(mockOpts{allocationName: "Q2-2026-Climate", provisionedAt: ago(time.Minute)})
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got := slurm.all(); len(got) != 1 || got[0].Account != "q2-2026-climate" {
		t.Errorf("unexpected associations: %+v", got)
	}
}

// Make sure a failed core lookup is returned as the handler's error and not
// only logged, so the bus can tell the delivery failed.
func TestMembershipCreationReturnsCoreError(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	lookupErr := errors.New("core unavailable")
	core.GetComputeAllocationFunc = func(context.Context, string) (*models.ComputeAllocation, error) {
		return nil, lookupErr
	}

	err := NewAssociationSubscriber(&fakeSlurmClient{}, nil, core, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())
	if !errors.Is(err, lookupErr) {
		t.Fatalf("expected the core lookup error, got %v", err)
	}
}

// An unprovisioned account must NOT get an association: slurmctld would cache
// the failed uid lookup and reject the user's jobs. Its provision event writes it,
// so the handler returns no error.
func TestMembershipCreationDefersWhenNotProvisioned(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: nil})
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())
	if err != nil {
		t.Fatalf("expected no error for an unprovisioned account, got %v", err)
	}

	if n := len(slurm.all()); n != 0 {
		t.Fatalf("expected no association for an unprovisioned account, got %d", n)
	}
}

// A member with no cluster account yet is deferred the same way.
func TestMembershipCreationDefersWhenAccountMissing(t *testing.T) {
	core := coreMock(mockOpts{})
	core.GetComputeClusterUserByPairFunc = func(context.Context, string, string) (*models.ComputeClusterUser, error) {
		return nil, service.ErrNotFound
	}
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())
	if err != nil {
		t.Fatalf("expected no error for a missing account, got %v", err)
	}
	if n := len(slurm.all()); n != 0 {
		t.Fatalf("expected no association for a missing account, got %d", n)
	}
}

// Regression: the membership path once wrote a record with no limits, and
// Slurm's last-write-wins upsert erased limits a per-member quota had set.
func TestMembershipCreationKeepsQuotaLimits(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		resources:     []models.ComputeClusterResource{{ID: "res-1", Name: "compute"}},
		quotas: []models.ComputeAllocationMembershipResourceQuota{{
			ID: "quota-1", ComputeAllocationMembershipID: "mem-1", ComputeClusterResourceID: "res-1",
			SUAmount: new(int64(4)),
		}},
	})
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())

	got := slurm.all()
	if len(got) != 1 {
		t.Fatalf("expected 1 association, got %d", len(got))
	}
	if len(got[0].Limits.GrpTRESMins) != 1 || got[0].Limits.GrpTRESMins[0].Count != 240 {
		t.Errorf("quota amount not carried into the association: %+v", got[0].Limits)
	}
}

// Quotas scope the member to their resources' child accounts, each in its partition and capped at its quota,
// and take the member out of the allocation's pool.
func TestMembershipCreationScopesQuotasToChildAccounts(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		resources:     []models.ComputeClusterResource{{ID: "res-1", Name: "cpu"}, {ID: "res-2", Name: "GPU"}},
		quotas: []models.ComputeAllocationMembershipResourceQuota{
			{ID: "quota-1", ComputeAllocationMembershipID: "mem-1", ComputeClusterResourceID: "res-1", SUAmount: new(int64(2))},
			{ID: "quota-2", ComputeAllocationMembershipID: "mem-1", ComputeClusterResourceID: "res-2", SUAmount: new(int64(4))},
		},
	})
	slurm := &fakeSlurmClient{}
	if err := NewAssociationSubscriber(slurm, nil, core, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership()); err != nil {
		t.Fatalf("handle: %v", err)
	}

	want := []client.Association{
		{Account: "test-alloc-cpu", Cluster: "testcluster", User: "testuser", Partition: "cpu", Limits: client.AssocLimits{GrpTRESMins: suCap(new(int64(2)))}},
		{Account: "test-alloc-gpu", Cluster: "testcluster", User: "testuser", Partition: "GPU", Limits: client.AssocLimits{GrpTRESMins: suCap(new(int64(4)))}},
	}
	if got := slurm.all(); !reflect.DeepEqual(got, want) {
		t.Errorf("associations: got %+v, want %+v", got, want)
	}
	if got := slurm.allDeletes(); len(got) != 1 || got[0].Account != "test-alloc" {
		t.Errorf("expected the member out of the allocation's pool, got deletes %+v", got)
	}
	var parents []string
	for _, a := range slurm.accounts {
		if a.Parent != "" {
			parents = append(parents, a.Name+"<"+a.Parent)
		}
	}
	if want := []string{"test-alloc-cpu<test-alloc", "test-alloc-gpu<test-alloc"}; !reflect.DeepEqual(parents, want) {
		t.Errorf("child accounts: got %v, want %v", parents, want)
	}
}

func TestReconcilerWritesAssociationsForProvisionedMembers(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	if n := len(slurm.all()); n != 1 {
		t.Fatalf("expected the reconciler to write 1 association, got %d", n)
	}
}

// A member with no account on another cluster must not stop this cluster's pass.
func TestReconcilerSkipsMembershipsOnUnprovisionedClusters(t *testing.T) {
	elsewhere := models.ComputeAllocationMembership{
		ID: "mem-2", ComputeAllocationID: "alloc-2", UserID: "user-1", MembershipStatus: models.ComputeAllocationMembershipActive,
	}
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{elsewhere, testMembership()},
	})
	getAllocation, getAccount := core.GetComputeAllocationFunc, core.GetComputeClusterUserByPairFunc
	core.GetComputeAllocationFunc = func(ctx context.Context, id string) (*models.ComputeAllocation, error) {
		alloc, err := getAllocation(ctx, id)
		if id == "alloc-2" {
			alloc.ComputeClusterID = "cluster-2"
		}
		return alloc, err
	}
	core.GetComputeClusterUserByPairFunc = func(ctx context.Context, clusterID, userID string) (*models.ComputeClusterUser, error) {
		if clusterID == "cluster-2" {
			return nil, service.ErrNotFound
		}
		return getAccount(ctx, clusterID, userID)
	}
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	if n := len(slurm.all()); n != 1 {
		t.Fatalf("expected the provisioned cluster's association, got %d", n)
	}
}

// Another cluster's memberships are not written here.
func TestReconcilerLeavesOtherClustersAssociations(t *testing.T) {
	elsewhere := models.ComputeAllocationMembership{
		ID: "mem-2", ComputeAllocationID: "alloc-2", UserID: "user-1", MembershipStatus: models.ComputeAllocationMembershipActive,
	}
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{elsewhere},
	})
	getAllocation, getCluster := core.GetComputeAllocationFunc, core.GetComputeClusterFunc
	core.GetComputeAllocationFunc = func(ctx context.Context, id string) (*models.ComputeAllocation, error) {
		alloc, err := getAllocation(ctx, id)
		alloc.ComputeClusterID = "cluster-2"
		return alloc, err
	}
	core.GetComputeClusterFunc = func(ctx context.Context, id string) (*models.ComputeCluster, error) {
		if id == "cluster-2" {
			return &models.ComputeCluster{ID: id, Name: "othercluster"}, nil
		}
		return getCluster(ctx, id)
	}
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	if got := slurm.all(); len(got) != 0 {
		t.Fatalf("expected no write for another cluster, got %+v", got)
	}
}

func TestReconcilerSkipsUnprovisionedAndTooFreshAccounts(t *testing.T) {
	cases := map[string]*time.Time{
		"never provisioned": nil,
		"inside grace":      ago(time.Second),
	}
	for name, provisioned := range cases {
		t.Run(name, func(t *testing.T) {
			core := coreMock(mockOpts{
				provisionedAt: provisioned,
				memberships:   []models.ComputeAllocationMembership{testMembership()},
			})
			slurm := &fakeSlurmClient{}
			NewAssociationSubscriber(slurm, nil, core, 0, 30*time.Second).reconcile(context.Background())

			if n := len(slurm.all()); n != 0 {
				t.Fatalf("expected no association, got %d", n)
			}
		})
	}
}

func TestReconcilerSkipsInactiveMemberships(t *testing.T) {
	inactive := testMembership()
	inactive.MembershipStatus = models.ComputeAllocationMembershipInactive
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{inactive},
	})
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	if n := len(slurm.all()); n != 0 {
		t.Fatalf("expected no association for an inactive membership, got %d", n)
	}
}

// The sweep reads what the cluster already has, so a steady-state pass writes
// nothing instead of re-declaring every member every interval.
func TestReconcilerSkipsAssociationsAlreadyCorrect(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser"},
		{Account: noAllocation, Cluster: "testcluster", User: "testuser"},
	}}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	if n := len(slurm.all()); n != 0 {
		t.Fatalf("expected no writes when the association already matches, got %d", n)
	}
}

// Drifted limits are repaired: same key, different limits, so it rewrites.
func TestReconcilerRewritesAssociationWithDriftedLimits(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
		resources:     []models.ComputeClusterResource{{ID: "res-1", Name: "compute"}},
		quotas: []models.ComputeAllocationMembershipResourceQuota{{
			ID: "quota-1", ComputeAllocationMembershipID: "mem-1", ComputeClusterResourceID: "res-1",
			SUAmount: new(int64(4)),
		}},
	})
	// Cluster has the association but without the quota's limits.
	slurm := &fakeSlurmClient{existing: []client.Association{{
		Account: "test-alloc-compute", Cluster: "testcluster", User: "testuser", Partition: "compute",
	}}}
	NewAssociationSubscriber(slurm, nil, core, 0, 0).reconcile(context.Background())

	got := slurm.all()
	if len(got) != 1 {
		t.Fatalf("expected the drifted association to be rewritten, got %d writes", len(got))
	}
	if len(got[0].Limits.GrpTRESMins) != 1 || got[0].Limits.GrpTRESMins[0].Count != 240 {
		t.Errorf("rewrite did not restore the quota limits: %+v", got[0].Limits)
	}
}

// A mapping's child account sits under the allocation's account, capped at the mapping's SUs with its other limits
// carried over; a deletion removes the child account's members.
func TestMappingEventsSetTheChildAccountSUCap(t *testing.T) {
	core := coreMock(mockOpts{resources: []models.ComputeClusterResource{{ID: "res-1", Name: "compute"}}})
	slurm := &fakeSlurmClient{existing: []client.Association{{
		Account: "test-alloc-compute", Cluster: "testcluster",
		Limits: client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 8}}, GrpTRESMins: []client.TRES{{Type: "billing", Count: 600}, {Type: "cpu", Count: 5}}},
	}}}
	sub := NewAssociationSubscriber(slurm, nil, core, 0, 0)
	mapping := models.ComputeAllocationResourceMapping{ID: "map-1", ComputeAllocationID: "alloc-1", ComputeClusterResourceID: "res-1", SUAmount: new(int64(4))}

	if err := sub.handleComputeAllocationResourceMappingUpdated(context.Background(), mapping); err != nil {
		t.Fatalf("update: %v", err)
	}
	if want := (client.Account{Name: "test-alloc-compute", Description: "test-alloc-compute", Parent: "test-alloc"}); !reflect.DeepEqual(slurm.accounts, []client.Account{want}) {
		t.Errorf("child account: got %+v, want %+v", slurm.accounts, want)
	}
	want := client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 8}}, GrpTRESMins: []client.TRES{{Type: "billing", Count: 240}, {Type: "cpu", Count: 5}}}
	if got := slurm.all(); len(got) != 1 || got[0].Account != "test-alloc-compute" || !reflect.DeepEqual(got[0].Limits, want) {
		t.Errorf("child account cap: got %+v, want %+v", got, want)
	}

	// A deletion fails, removing nothing, until SLURM holds the cap Custos set.
	if err := sub.handleComputeAllocationResourceMappingDeleted(context.Background(), mapping); !errors.Is(err, errConflict) || len(slurm.allDeletes()) != 0 {
		t.Fatalf("delete with a changed cap: err = %v, deletes %+v, want a conflict and none", err, slurm.allDeletes())
	}
	slurm.existing[0].Limits.GrpTRESMins[0].Count = 240
	if err := sub.handleComputeAllocationResourceMappingDeleted(context.Background(), mapping); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got := slurm.allDeletes(); !reflect.DeepEqual(got, []client.AssocFilter{{Cluster: "testcluster", Account: "test-alloc-compute"}}) {
		t.Errorf("deletion: got %+v", got)
	}
}

// An unset SU amount writes no billing cap, and 0 caps billing at 0, which blocks jobs.
func TestSUCap(t *testing.T) {
	if got := suCap(nil); got != nil {
		t.Errorf("suCap(nil) = %v, want no cap", got)
	}
	if got := suCap(new(int64(0))); !reflect.DeepEqual(got, []client.TRES{{Type: "billing", Count: 0}}) {
		t.Errorf("suCap(0) = %v, want a billing cap of 0", got)
	}
}
