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
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/qos"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

type fakeSlurmClient struct {
	mu           sync.Mutex
	upserts      []client.Association
	defaults     []string
	deletes      []client.AssocFilter
	existing     []client.Association
	listErr      map[string]error // by cluster name
	deletedUsers []string
	qos          *client.QoS
	qosUpserts   []client.QoS
}

func (f *fakeSlurmClient) ListTRES() ([]client.TRES, error) {
	return []client.TRES{{Type: "cpu"}, {Type: "mem"}, {Type: "gres", Name: "gpu"}}, nil
}

func (f *fakeSlurmClient) GetQoS(string) (*client.QoS, error) { return f.qos, nil }

func (f *fakeSlurmClient) UpsertQoS(q client.QoS) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.qosUpserts = append(f.qosUpserts, q)
	return nil
}

func (f *fakeSlurmClient) DeleteQoS(string) error { return nil }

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

func (f *fakeSlurmClient) ListAssociations(filter client.AssocFilter) ([]client.Association, error) {
	return f.existing, f.listErr[filter.Cluster]
}

func (f *fakeSlurmClient) CreateAccount(client.Account, string) error { return nil }

func (f *fakeSlurmClient) SetDefaultAccount(_, user, account string) error {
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
	allocationStatus  models.AllocationStatus
	unmanagedAccounts bool
	provisionedAt     *time.Time
	memberships       []models.ComputeAllocationMembership
	applied           map[string]map[string]string // by target
}

// memberTarget is the applied-state target of testMembership's association.
const memberTarget = "association/testcluster/test-alloc/testuser"

func coreMock(o mockOpts) *service.CoreServiceMock {
	allocStatus := o.allocationStatus
	if allocStatus == "" {
		allocStatus = models.ACTIVE
	}
	allocName := o.allocationName
	if allocName == "" {
		allocName = "test-alloc"
	}
	return withAppliedStates(&service.CoreServiceMock{
		GetComputeAllocationFunc: func(ctx context.Context, id string) (*models.ComputeAllocation, error) {
			return &models.ComputeAllocation{ID: id, Name: allocName, ComputeClusterID: "cluster-1", Status: allocStatus}, nil
		},
		GetComputeClusterFunc: func(ctx context.Context, id string) (*models.ComputeCluster, error) {
			return &models.ComputeCluster{ID: id, Name: "testcluster"}, nil
		},
		GetUserFunc: func(ctx context.Context, id string) (*models.User, error) {
			return &models.User{ID: id}, nil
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
				{ID: "alloc-1", Name: allocName, ComputeClusterID: clusterID, Status: allocStatus},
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
		ListAllocationsForUserFunc: func(ctx context.Context, userID string) ([]models.ComputeAllocationMembership, error) {
			return o.memberships, nil
		},
		ListMembersForAllocationFunc: func(ctx context.Context, allocationID string) ([]store.MembershipWithUser, error) {
			out := make([]store.MembershipWithUser, 0, len(o.memberships))
			for _, m := range o.memberships {
				out = append(out, store.MembershipWithUser{ComputeAllocationMembership: m, LocalUsername: "testuser"})
			}
			return out, nil
		},
		CreateAuditEventFunc: func(ctx context.Context, event *models.AuditEvent) (*models.AuditEvent, error) {
			return event, nil
		},
	}, o.applied)
}

// withAppliedStates keeps the core's applied states in applied, by target.
func withAppliedStates(core *service.CoreServiceMock, applied map[string]map[string]string) *service.CoreServiceMock {
	if applied == nil {
		applied = map[string]map[string]string{}
	}
	core.GetConnectorAppliedStateFunc = func(_ context.Context, _, target string) (map[string]string, error) {
		return applied[target], nil
	}
	core.SetConnectorAppliedStateFunc = func(_ context.Context, _, target string, state map[string]string) error {
		applied[target] = state
		return nil
	}
	return core
}

func ago(d time.Duration) *time.Time {
	t := time.Now().Add(-d)
	return &t
}

func testMembership() models.ComputeAllocationMembership {
	return models.ComputeAllocationMembership{
		ID: "mem-1", ComputeAllocationID: "alloc-1", UserID: "user-1",
		MembershipStatus: models.ACTIVE,
	}
}

// Make sure a member created inactive gets no association.
func TestMembershipCreationSkipsInactiveMember(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	slurm := &fakeSlurmClient{}
	membership := testMembership()
	membership.MembershipStatus = models.INACTIVE
	if err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), membership); err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if n := len(slurm.all()); n != 0 {
		t.Fatalf("expected no association for an inactive member, got %d", n)
	}
}

func TestMembershipCreationWritesAssociationWhenProvisioned(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).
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
	err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())
	if err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	if got := strings.Join(slurm.defaults, ","); got != "testuser=none" {
		t.Errorf("defaults = %q, want testuser=none", got)
	}
}

// Make sure the Slurm account is the allocation name in lowercase, since the accounting database expects lowercase names.
func TestMembershipCreationLowercasesTheAccount(t *testing.T) {
	core := coreMock(mockOpts{allocationName: "Q2-2026-Climate", provisionedAt: ago(time.Minute)})
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).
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

	err := NewAssociationSubscriber(&fakeSlurmClient{}, nil, core, fakeQoSGrants{}, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())
	if !errors.Is(err, lookupErr) {
		t.Fatalf("expected the core lookup error, got %v", err)
	}
}

// An unprovisioned account must NOT get an association: slurmctld would cache
// the failed uid lookup and reject the user's jobs. The reconciler picks it up,
// so the handler returns no error.
func TestMembershipCreationDefersWhenNotProvisioned(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: nil})
	slurm := &fakeSlurmClient{}
	err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).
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
	err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), testMembership())
	if err != nil {
		t.Fatalf("expected no error for a missing account, got %v", err)
	}
	if n := len(slurm.all()); n != 0 {
		t.Fatalf("expected no association for a missing account, got %d", n)
	}
}

// Make sure a GPU resource, stored joined as "gres/gpu", is split into the type and name SLURM wants.
func TestTresForSplitsGpu(t *testing.T) {
	if got := tresFor("gres/gpu", 2); got != (client.TRES{Type: "gres", Name: "gpu", Count: 2}) {
		t.Fatalf("got %+v", got)
	}
	if got := tresFor("cpu", 8); got != (client.TRES{Type: "cpu", Count: 8}) {
		t.Fatalf("got %+v", got)
	}
}

// Regression: the membership path once wrote a record with no limits, and
// Slurm's last-write-wins upsert erased the member's limits.
func TestMembershipCreationKeepsMemberLimits(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	membership := testMembership()
	membership.ResourceLimits = []models.ResourceLimit{{ResourceType: "cpu", Limit: ptr(4), MaxMinutes: ptr(120)}}
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).
		handleComputeAllocationMembershipCreated(context.Background(), membership)

	got := slurm.all()
	if len(got) != 1 {
		t.Fatalf("expected 1 association, got %d", len(got))
	}
	if len(got[0].Limits.GrpTRES) != 1 || got[0].Limits.GrpTRES[0].Count != 4 {
		t.Errorf("limit amount not carried into the association: %+v", got[0].Limits)
	}
	if len(got[0].Limits.GrpTRESMins) != 1 || got[0].Limits.GrpTRESMins[0].Count != 120 {
		t.Errorf("limit time not carried into the association: %+v", got[0].Limits)
	}
}

func TestReconcilerWritesAssociationsForProvisionedMembers(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

	if n := len(slurm.all()); n != 1 {
		t.Fatalf("expected the reconciler to write 1 association, got %d", n)
	}
	if qos := slurm.all()[0].QoS; qos != nil {
		t.Errorf("expected no QoS, so the account's QoS is inherited; got %v", qos)
	}
}

func TestReconcilerSkipsClusterWhenAssociationsCannotBeRead(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	clusters := []models.ComputeCluster{{ID: "cluster-1", Name: "testcluster"}, {ID: "cluster-2", Name: "othercluster"}}
	core.ListComputeClustersFunc = func(context.Context) ([]models.ComputeCluster, error) { return clusters, nil }
	core.GetComputeClusterFunc = func(_ context.Context, id string) (*models.ComputeCluster, error) {
		for _, c := range clusters {
			if c.ID == id {
				return &c, nil
			}
		}
		return nil, service.ErrNotFound
	}
	getAllocation := core.GetComputeAllocationFunc
	core.GetComputeAllocationFunc = func(ctx context.Context, id string) (*models.ComputeAllocation, error) {
		alloc, err := getAllocation(ctx, id)
		if id == "alloc-2" {
			alloc.ComputeClusterID = "cluster-2"
		}
		return alloc, err
	}
	core.ListAllocationsForUserFunc = func(context.Context, string) ([]models.ComputeAllocationMembership, error) {
		return []models.ComputeAllocationMembership{testMembership(), {
			ID: "mem-2", ComputeAllocationID: "alloc-2", UserID: "user-1", MembershipStatus: models.ACTIVE,
		}}, nil
	}
	slurm := &fakeSlurmClient{listErr: map[string]error{"testcluster": errors.New("dns timeout")}}
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

	got := slurm.all()
	if len(got) != 1 || got[0].Cluster != "othercluster" || len(slurm.allDeletes()) != 0 {
		t.Fatalf("expected only othercluster to be written, got upserts %+v and deletes %+v", got, slurm.allDeletes())
	}
}

// A member with no account on another cluster must not stop this cluster's pass.
func TestReconcilerSkipsMembershipsOnUnprovisionedClusters(t *testing.T) {
	elsewhere := models.ComputeAllocationMembership{
		ID: "mem-2", ComputeAllocationID: "alloc-2", UserID: "user-1", MembershipStatus: models.ACTIVE,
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
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

	if n := len(slurm.all()); n != 1 {
		t.Fatalf("expected the provisioned cluster's association, got %d", n)
	}
}

// Another cluster's memberships are not written here.
func TestReconcilerLeavesOtherClustersAssociations(t *testing.T) {
	elsewhere := models.ComputeAllocationMembership{
		ID: "mem-2", ComputeAllocationID: "alloc-2", UserID: "user-1", MembershipStatus: models.ACTIVE,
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
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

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
			NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

			if n := len(slurm.all()); n != 0 {
				t.Fatalf("expected no association, got %d", n)
			}
		})
	}
}

func TestReconcilerSkipsInactiveMemberships(t *testing.T) {
	inactive := testMembership()
	inactive.MembershipStatus = models.INACTIVE
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{inactive},
	})
	slurm := &fakeSlurmClient{}
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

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
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

	if n := len(slurm.all()); n != 0 {
		t.Fatalf("expected no writes when the association already matches, got %d", n)
	}
}

func TestReconcilerKeepsPartitionAssociationsOfActiveMembers(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
	})
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser"},
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser", Partition: "gpu"},
		{Account: noAllocation, Cluster: "testcluster", User: "testuser"},
	}}
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

	if d := slurm.allDeletes(); len(d) != 0 {
		t.Fatalf("expected the partition association set outside Custos to be kept, got deletes %+v", d)
	}
}

func TestReconcilerClearsDroppedLimit(t *testing.T) {
	member := client.Association{Account: "test-alloc", Cluster: "testcluster", User: "testuser"}
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{testMembership()},
		applied:       map[string]map[string]string{assocTarget(member): {"GrpTRES cpu": "4"}},
	})
	none := client.Association{Account: noAllocation, Cluster: "testcluster", User: "testuser"}
	member.Limits.GrpTRES = []client.TRES{{Type: "cpu", Count: 4}, {Type: "mem", Count: 1024}}
	slurm := &fakeSlurmClient{existing: []client.Association{member, none}}
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

	got := slurm.all()
	want := []client.TRES{{Type: "cpu", Count: client.NoLimit}, {Type: "mem", Count: 1024}}
	if len(got) != 1 || !slices.Equal(got[0].Limits.GrpTRES, want) {
		t.Fatalf("expected cpu cleared and the mem limit set outside Custos kept, got %+v", got)
	}

	member.Limits.GrpTRES = []client.TRES{{Type: "mem", Count: 1024}}
	slurm = &fakeSlurmClient{existing: []client.Association{member, none}}
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())
	if n := len(slurm.all()); n != 0 {
		t.Fatalf("expected no rewrite once the limit is cleared, got %d writes", n)
	}
}

// Drifted limits are repaired: same key, different limits, so it rewrites.
func TestReconcilerRewritesAssociationWithDriftedLimits(t *testing.T) {
	membership := testMembership()
	membership.ResourceLimits = []models.ResourceLimit{{ResourceType: "cpu", Limit: ptr(4)}}
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		memberships:   []models.ComputeAllocationMembership{membership},
		// Custos last wrote it without limits.
		applied: map[string]map[string]string{memberTarget: {}},
	})
	// Cluster has the association but without the member's limits.
	slurm := &fakeSlurmClient{existing: []client.Association{{
		Account: "test-alloc", Cluster: "testcluster", User: "testuser",
	}}}
	NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).reconcile(context.Background())

	got := slurm.all()
	if len(got) != 1 {
		t.Fatalf("expected the drifted association to be rewritten, got %d writes", len(got))
	}
	if len(got[0].Limits.GrpTRES) != 1 || got[0].Limits.GrpTRES[0].Count != 4 {
		t.Errorf("rewrite did not restore the member's limits: %+v", got[0].Limits)
	}
}

// fakeQoSGrants grants every allocation and member the same QoS.
type fakeQoSGrants struct {
	allocation, member []string
}

func (f fakeQoSGrants) AllocationQoS(context.Context, string) ([]string, error) {
	return f.allocation, nil
}
func (f fakeQoSGrants) MembershipQoS(context.Context, string) ([]string, error) { return f.member, nil }

// Make sure a member's association carries its own QoS, else the allocation's, over any QoS SLURM holds.
func TestMemberQoSIsOwnElseAllocation(t *testing.T) {
	cases := []struct {
		name      string
		allocQoS  []string
		memberQoS []string
		liveQoS   []string
		wantQoS   string
	}{
		{name: "inherits allocation", allocQoS: []string{"normal", "long"}, wantQoS: "normal,long"},
		{name: "neither has qos", wantQoS: ""},
		{name: "member's own", allocQoS: []string{"normal"}, memberQoS: []string{"boost"}, wantQoS: "boost"},
		{name: "drops own for allocation's", allocQoS: []string{"normal"}, liveQoS: []string{"boost"}, wantQoS: "normal"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := mockOpts{provisionedAt: ago(time.Minute)}
			slurm := &fakeSlurmClient{}
			if tc.liveQoS != nil {
				live := client.Association{Account: "test-alloc", Cluster: "testcluster", User: "testuser", QoS: tc.liveQoS}
				slurm.existing = []client.Association{live}
				opts.applied = map[string]map[string]string{memberTarget: assocProps(live)}
			}
			core := coreMock(opts)
			membership := testMembership()
			sub := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{allocation: tc.allocQoS, member: tc.memberQoS}, 0, 0)
			if err := sub.handleComputeAllocationMembershipUpdated(context.Background(), membership); err != nil {
				t.Fatalf("expected no error, got %v", err)
			}
			if len(slurm.all()) != 1 {
				t.Fatalf("expected one association, got %+v", slurm.all())
			}
			got := slurm.all()[0]
			if strings.Join(got.QoS, ",") != tc.wantQoS {
				t.Fatalf("qos = %v, want %q", got.QoS, tc.wantQoS)
			}
			wire, _ := got.MarshalJSON()
			if hasQoS := strings.Contains(string(wire), `"qos"`); hasQoS != (tc.wantQoS != "") {
				t.Fatalf("wire %s: qos field present = %v", wire, hasQoS)
			}
		})
	}
}

// Make sure a QoS write clears each TRES limit SLURM has that the QoS no longer sets, since SLURM merges TRES lists.
func TestQoSWriteClearsDroppedTRES(t *testing.T) {
	slurm := &fakeSlurmClient{qos: &client.QoS{Name: "long", GrpTRES: []client.TRES{{Type: "cpu", Count: 8}, {Type: "gres", Name: "gpu", Count: 2}}}}
	q := qos.QoS{ID: "qos-1", Name: "long", ResourceLimits: []qos.ResourceLimit{{ResourceLimit: models.ResourceLimit{ResourceType: "cpu", Limit: ptr(16)}}}}
	core := coreMock(mockOpts{applied: map[string]map[string]string{"qos/long": qosProps(*slurm.qos)}})
	if err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).handleQoSUpdated(context.Background(), q); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	got := slurm.qosUpserts[0].GrpTRES
	want := []client.TRES{{Type: "cpu", Count: 16}, {Type: "gres", Name: "gpu", Count: -1}}
	if !slices.Equal(got, want) {
		t.Fatalf("GrpTRES = %+v, want %+v", got, want)
	}
}

// Make sure creating a QoS SLURM already has fails without writing it, since Custos does not own that QoS,
// while a retry of Custos's own landed write goes through.
func TestQoSCreateRefusesAnExistingSlurmQoS(t *testing.T) {
	slurm := &fakeSlurmClient{qos: &client.QoS{Name: "normal", Description: "Normal QOS default"}}
	q := qos.QoS{ID: "qos-1", Name: "normal", Description: "Custos normal"}
	subscriber := NewAssociationSubscriber(slurm, nil, coreMock(mockOpts{}), fakeQoSGrants{}, 0, 0)
	if err := subscriber.handleQoSCreated(context.Background(), q); !errors.Is(err, events.ErrPermanent) || len(slurm.qosUpserts) != 0 {
		t.Fatalf("expected a permanent error and no write, got %v and %d writes", err, len(slurm.qosUpserts))
	}
	slurm.qos.Description = q.Description
	if err := subscriber.handleQoSCreated(context.Background(), q); err != nil || len(slurm.qosUpserts) != 1 {
		t.Fatalf("expected the retry to write, got %v and %d writes", err, len(slurm.qosUpserts))
	}
}

// Make sure a membership update that drops limits clears the limits Custos applied on the member's association.
func TestMembershipUpdateClearsDroppedLimit(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), applied: map[string]map[string]string{
		memberTarget: {"GrpTRES cpu": "4", "MaxTRESPerJob mem": "64"},
	}})
	slurm := &fakeSlurmClient{existing: []client.Association{{
		Account: "test-alloc", Cluster: "testcluster", User: "testuser",
		Limits: client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 4}}, MaxTRESPerJob: []client.TRES{{Type: "mem", Count: 64}}},
	}}}
	if err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).handleComputeAllocationMembershipUpdated(context.Background(), testMembership()); err != nil {
		t.Fatalf("expected no error, got %v", err)
	}
	limits := slurm.all()[0].Limits
	if got := limits.GrpTRES; len(got) != 1 || got[0].Type != "cpu" || got[0].Count != -1 {
		t.Fatalf("GrpTRES = %+v, want cpu cleared", got)
	}
	if got := limits.MaxTRESPerJob; len(got) != 1 || got[0].Type != "mem" || got[0].Count != -1 {
		t.Fatalf("MaxTRESPerJob = %+v, want mem cleared", got)
	}
}

// Make sure a parent's MaxTRESPerJob that SLURM reads back on a member is not drift, and a changed one is.
func TestNeedsLimitUpdateAllowsInheritedMaxTRESPerJob(t *testing.T) {
	want, got := client.Association{}, client.Association{}
	want.Limits.MaxTRESPerJob = []client.TRES{{Type: "cpu", Count: 4}}
	got.Limits.MaxTRESPerJob = []client.TRES{{Type: "cpu", Count: 4}, {Type: "mem", Count: 64}}
	if needsLimitUpdate(got, want) {
		t.Errorf("inherited mem limit read as drift")
	}
	got.Limits.MaxTRESPerJob[0].Count = 8
	if !needsLimitUpdate(got, want) {
		t.Errorf("changed cpu limit not read as drift")
	}
}

// Make sure limits on two TRES of one type are compared by name.
func TestNeedsLimitUpdateComparesTRESByName(t *testing.T) {
	current, desired := client.Association{}, client.Association{}
	desired.Limits.GrpTRES = []client.TRES{{Type: "gres", Name: "gpu", Count: 2}, {Type: "gres", Name: "fpga", Count: 1}}
	current.Limits.GrpTRES = []client.TRES{{Type: "gres", Name: "gpu", Count: 1}, {Type: "gres", Name: "fpga", Count: 1}}
	if !needsLimitUpdate(current, desired) {
		t.Errorf("changed gres/gpu limit not read as drift")
	}
}

// Make sure a per-job limit read back from the parent is not drift, while one SLURM set on the object is.
func TestDriftIgnoresInheritedValues(t *testing.T) {
	const cpu = "MaxTRESPerJob cpu"
	inherited := props{cpu: "4"}
	for name, tc := range map[string]struct {
		live, applied, desired string
		conflicts              int
	}{
		"sets own over inherited":   {live: "4", applied: "", desired: "8"},
		"clears while inherited":    {live: "4", applied: "", desired: ""},
		"own equals inherited":      {live: "4", applied: "4", desired: "8"},
		"changed outside of Custos": {live: "16", applied: "", desired: "8", conflicts: 1},
	} {
		if got := drift(props{cpu: tc.live}, inherited, props{cpu: tc.applied}, props{cpu: tc.desired}); len(got) != tc.conflicts {
			t.Errorf("%s: got %+v, want %d conflicts", name, got, tc.conflicts)
		}
	}
}

func ptr(v int64) *int64 { return &v }
