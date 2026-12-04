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
	"testing"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/qos"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// Make sure a member write goes ahead while SLURM holds what Custos last applied
// or Custos has no record, an override writes over drift, and an unknown TRES blocks even an override.
func TestMemberWriteChecksSlurmForConflicts(t *testing.T) {
	cases := []struct {
		name      string
		resource  string
		live      float64
		applied   map[string]string
		override  bool
		wantWrite bool
		wantDiff  models.ConflictDiff
	}{
		{name: "no record, live matches", resource: "cpu", live: 4, wantWrite: true},
		{name: "no record, live differs", resource: "cpu", live: 8, wantWrite: true},
		{name: "live unchanged since applied", resource: "cpu", live: 2, applied: map[string]string{"GrpTRES cpu": "2"}, wantWrite: true},
		{name: "live changed since applied", resource: "cpu", live: 8, applied: map[string]string{"GrpTRES cpu": "2"},
			wantDiff: models.ConflictDiff{Property: "GrpTRES cpu", Custos: "4", Endpoint: "8", Kind: models.ConflictDiffers}},
		{name: "override", resource: "cpu", live: 8, applied: map[string]string{"GrpTRES cpu": "4"}, override: true, wantWrite: true},
		{name: "unknown TRES", resource: "gres/fpga", override: true,
			wantDiff: models.ConflictDiff{Property: "TRES type", Custos: "gres/fpga", Kind: models.ConflictMissingOnEndpoint, Ephemeral: true}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			applied := map[string]map[string]string{}
			if tc.applied != nil {
				applied[memberTarget] = tc.applied
			}
			core := coreMock(mockOpts{
				provisionedAt: ago(time.Minute),
				applied:       applied,
			})
			slurm := &fakeSlurmClient{existing: []client.Association{{Account: "test-alloc", Cluster: "testcluster", User: "testuser",
				Limits: client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: tc.live}}}}}}
			ctx := context.Background()
			if tc.override {
				ctx = events.WithConflictOverride(ctx)
			}

			err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).handleComputeAllocationMembershipCreated(ctx, limitedMembership(tc.resource))

			if wrote := len(slurm.all()) == 1; wrote != tc.wantWrite {
				t.Fatalf("wrote = %v, want %v (err %v)", wrote, tc.wantWrite, err)
			}
			if tc.wantWrite {
				if err != nil || applied[memberTarget]["GrpTRES cpu"] != "4" {
					t.Fatalf("expected the write saved as applied, got err %v applied %v", err, applied[memberTarget])
				}
				return
			}
			var conflict *events.ConflictError
			if !errors.As(err, &conflict) || len(conflict.Diffs) != 1 || conflict.Diffs[0] != tc.wantDiff {
				t.Fatalf("expected conflict %+v, got %v", tc.wantDiff, err)
			}
		})
	}
}

// Make sure a member conflict on reactivation pauses the delivery with that member's diffs.
func TestAllocationReactivationPausesOnMemberConflict(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{limitedMembership("cpu")},
		applied: map[string]map[string]string{memberTarget: {"GrpTRES cpu": "2"}}})
	slurm := &fakeSlurmClient{existing: []client.Association{{Account: "test-alloc", Cluster: "testcluster", User: "testuser",
		Limits: client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 8}}}}}}
	alloc := models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ACTIVE}

	err := NewAssociationSubscriber(slurm, nil, core, fakeQoSGrants{}, 0, 0).handleComputeAllocationUpdated(context.Background(), alloc)

	var conflict *events.ConflictError
	if !errors.As(err, &conflict) || len(conflict.Diffs) != 1 || conflict.Diffs[0].Property != "testuser GrpTRES cpu" {
		t.Fatalf("expected the member's diff, got %v", err)
	}
}

// Make sure a QoS write pauses on a SLURM QoS changed since Custos applied it, an override
// writes over it, a QoS without a record is taken over, and a limit set outside Custos is kept.
func TestQoSWriteChecksSlurmForConflicts(t *testing.T) {
	cpu := []client.TRES{{Type: "cpu", Count: 8}}
	cases := []struct {
		name      string
		live      client.QoS
		applied   map[string]string
		override  bool
		wantWrite bool
	}{
		{name: "no record, live differs", live: client.QoS{Name: "long", Priority: 10}, wantWrite: true},
		{name: "override", live: client.QoS{Name: "long", Priority: 10}, applied: qosProps(client.QoS{Priority: 20}), override: true, wantWrite: true},
		{name: "live changed since applied", live: client.QoS{Name: "long", Priority: 10}, applied: qosProps(client.QoS{Priority: 20})},
		{name: "limit set outside since applied", live: client.QoS{Name: "long", Priority: 20, GrpTRES: cpu}, applied: qosProps(client.QoS{Priority: 20}), wantWrite: true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			applied := map[string]map[string]string{}
			if tc.applied != nil {
				applied["qos/long"] = tc.applied
			}
			slurm := &fakeSlurmClient{qos: &tc.live}
			ctx := context.Background()
			if tc.override {
				ctx = events.WithConflictOverride(ctx)
			}

			err := NewAssociationSubscriber(slurm, nil, coreMock(mockOpts{applied: applied}), fakeQoSGrants{}, 0, 0).
				handleQoSUpdated(ctx, qos.QoS{ID: "qos-1", Name: "long", Priority: 50})

			var conflict *events.ConflictError
			if !tc.wantWrite {
				if !errors.As(err, &conflict) || len(slurm.qosUpserts) != 0 {
					t.Fatalf("expected a conflict and no write, got err %v writes %+v", err, slurm.qosUpserts)
				}
				return
			}
			if err != nil || len(slurm.qosUpserts) != 1 || len(slurm.qosUpserts[0].GrpTRES) != 0 {
				t.Fatalf("expected a write clearing no limit, got err %v writes %+v", err, slurm.qosUpserts)
			}
		})
	}
}

// limitedMembership is testMembership with a GrpTRES of 4 on resourceType.
func limitedMembership(resourceType string) models.ComputeAllocationMembership {
	m := testMembership()
	m.ResourceLimits = []models.ResourceLimit{{ResourceType: resourceType, Limit: ptr(4)}}
	return m
}
