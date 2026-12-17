// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License. You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied. See the License for the
// specific language governing permissions and limitations
// under the License.

package subscribers

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/limits"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// Make sure an account write goes ahead while SLURM holds what Custos last applied, a change made in SLURM pauses it with SLURM untouched, Custos wins writes over the change, and Endpoint wins adopts SLURM's GrpTRES and QoS but never an SU cap.
func TestAccountWriteChecksSlurmForConflicts(t *testing.T) {
	account := func(cpu, billingMins float64, defaultQoS string, qos ...string) client.Association {
		return client.Association{Account: "test-alloc", Cluster: "testcluster", QoS: qos, DefaultQoS: defaultQoS, Limits: client.AssocLimits{
			GrpTRES: []client.TRES{{Type: "cpu", Count: cpu}}, GrpTRESMins: []client.TRES{{Type: "billing", Count: billingMins}},
		}}
	}
	// Custos last applied 4 CPUs and now wants 6.
	asApplied, wanted := account(4, 6000, "high", "high", "normal"), account(6, 6000, "high", "high", "normal")
	changed := account(8, 6000, "low", "normal", "low")
	changed.Limits.GrpTRES = append(changed.Limits.GrpTRES, client.TRES{Type: "mem", Count: 100})
	adopted := account(8, 6000, "low", "low", "normal")
	adopted.Limits.GrpTRES = changed.Limits.GrpTRES
	changes := models.ConflictDiffs{
		{Property: "GrpTRES cpu", Custos: "6", Endpoint: "8"},
		{Property: "GrpTRES mem", Custos: "", Endpoint: "100"},
		{Property: "QoS", Custos: "high, normal (default high)", Endpoint: "low, normal (default low)"},
	}
	suCap := models.ConflictDiffs{{Property: "GrpTRESMins billing", Custos: "6000", Endpoint: "30"}}

	for name, tc := range map[string]struct {
		live       client.Association
		resolution models.ConflictResolution
		diffs      models.ConflictDiffs
		written    *client.Association
	}{
		"unchanged in SLURM":      {live: asApplied, written: &wanted},
		"changed in SLURM":        {live: changed, diffs: changes},
		"Custos wins":             {live: changed, resolution: models.CustosWins, written: &wanted},
		"Endpoint wins":           {live: changed, resolution: models.EndpointWins, written: &adopted},
		"Endpoint wins an SU cap": {live: account(4, 30, "high", "high", "normal"), resolution: models.EndpointWins, diffs: suCap},
		"QoS first granted":       {live: account(4, 6000, "normal", "normal"), written: &wanted},
		"never applied by Custos": {live: changed, written: &wanted},
		"missing from SLURM":      {written: &wanted},
	} {
		t.Run(name, func(t *testing.T) {
			core := coreMock(mockOpts{mappings: []models.ComputeAllocationResourceMapping{{ComputeClusterResourceID: "cpu", SUAmount: 100}}})
			stored := &fakeLimits{
				limits:  map[string][]limits.ResourceLimit{"alloc-1": {{TRES: "cpu", GrpTRES: new(int64(6))}}},
				grants:  map[string][]string{"alloc-1": {"high", "normal"}},
				applied: map[string]map[string]string{"test-alloc/": assocProps(asApplied)},
			}
			slurm := &fakeSlurmClient{existing: []client.Association{tc.live}}
			switch name {
			case "QoS first granted":
				delete(stored.applied["test-alloc/"], "QoS")
			case "never applied by Custos":
				stored.applied = nil
			case "missing from SLURM":
				slurm.existing = nil
			}

			ctx := events.WithConflictResolution(context.Background(), tc.resolution)
			err := NewAssociationSubscriber(slurm, nil, core, stored, 0, 0).writeAccount(ctx, models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1"})

			conflict, _ := errors.AsType[*events.ConflictError](err)
			if tc.written == nil {
				if conflict == nil || !reflect.DeepEqual(conflict.Diffs, tc.diffs) || len(slurm.all()) != 0 {
					t.Fatalf("err = %v, writes = %+v, want conflict %+v and no write", err, slurm.all(), tc.diffs)
				}
				return
			}
			if got := slurm.all(); err != nil || len(got) != 1 || !reflect.DeepEqual(got[0], *tc.written) {
				t.Fatalf("err = %v, writes = %+v, want %+v", err, got, *tc.written)
			}
			if got := stored.applied["test-alloc/"]; !reflect.DeepEqual(got, assocProps(*tc.written)) {
				t.Errorf("applied = %v, want %v", got, assocProps(*tc.written))
			}
			if tc.resolution == models.EndpointWins {
				wantLimits := []limits.ResourceLimit{{TRES: "cpu", GrpTRES: new(int64(8))}, {TRES: "mem", GrpTRES: new(int64(100))}}
				if !reflect.DeepEqual(stored.limits["alloc-1"], wantLimits) || !reflect.DeepEqual(stored.grants["alloc-1"], []string{"low", "normal"}) {
					t.Errorf("stored limits = %+v, grant = %v, want SLURM's", stored.limits["alloc-1"], stored.grants["alloc-1"])
				}
			}
		})
	}
}

// Make sure a member's conflict pauses the allocation update that restores its association.
func TestAllocationUpdatePausesOnMemberConflict(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{testMembership()}})
	stored := &fakeLimits{applied: map[string]map[string]string{"test-alloc/testuser": {"GrpTRES cpu": "4"}}}
	slurm := &fakeSlurmClient{existing: []client.Association{{Account: "test-alloc", Cluster: "testcluster", User: "testuser", Limits: client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 8}}}}}}

	err := NewAssociationSubscriber(slurm, nil, core, stored, 0, 0).handleComputeAllocationUpdated(context.Background(), models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive})

	if _, ok := errors.AsType[*events.ConflictError](err); !ok {
		t.Fatalf("err = %v, want a conflict", err)
	}
}

// Make sure a resolution wins only the first conflict, the one the admin saw, and a later one pauses the delivery again.
func TestResolutionWinsOnlyTheFirstConflict(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute), memberships: []models.ComputeAllocationMembership{testMembership()}})
	stored := &fakeLimits{applied: map[string]map[string]string{"test-alloc/": {"GrpTRES cpu": "4"}, "test-alloc/testuser": {"GrpTRES cpu": "4"}}}
	changed := client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 8}}}
	slurm := &fakeSlurmClient{existing: []client.Association{
		{Account: "test-alloc", Cluster: "testcluster", Limits: changed},
		{Account: "test-alloc", Cluster: "testcluster", User: "testuser", Limits: changed},
	}}

	ctx := events.WithConflictResolution(context.Background(), models.CustosWins)
	err := NewAssociationSubscriber(slurm, nil, core, stored, 0, 0).handleComputeAllocationUpdated(ctx, models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive})

	if _, ok := errors.AsType[*events.ConflictError](err); !ok || len(slurm.all()) != 1 || slurm.all()[0].User != "" {
		t.Fatalf("err = %v, writes = %+v, want the account written and the member's conflict", err, slurm.all())
	}
}
