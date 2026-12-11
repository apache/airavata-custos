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
	"reflect"
	"testing"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/limits"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/models"
)

func ptr(n int64) *int64 { return &n }

func TestMemberAssociationCarriesLimitsAndSUCaps(t *testing.T) {
	core := coreMock(mockOpts{
		provisionedAt: ago(time.Minute),
		resources: []models.ComputeAllocationResource{
			{ID: "cpu", ResourceType: "cpu"}, {ID: "gpu-a", ResourceType: "gres/gpu"}, {ID: "gpu-b", ResourceType: "gres/gpu"},
		},
		quotas: []models.ComputeAllocationMembershipResourceQuota{
			{ComputeAllocationResourceID: "cpu", ResourceAmount: 10},
			{ComputeAllocationResourceID: "gpu-a", ResourceAmount: 2}, {ComputeAllocationResourceID: "gpu-b", ResourceAmount: 3},
		},
	})
	stored := &fakeLimits{
		limits: map[string][]limits.ResourceLimit{"mem-1": {{TRES: "cpu", GrpTRES: ptr(4)}}},
		grants: map[string][]string{"alloc-1": {"high", "normal"}},
	}
	slurm := &fakeSlurmClient{}
	sub := NewAssociationSubscriber(slurm, nil, core, stored, 0, 0)

	if err := sub.handleComputeAllocationMembershipResourceQuotaUpdated(context.Background(), models.ComputeAllocationMembershipResourceQuota{ComputeAllocationMembershipID: "mem-1"}); err != nil {
		t.Fatalf("handle: %v", err)
	}

	got := slurm.all()
	want := client.AssocLimits{
		GrpTRES:     []client.TRES{{Type: "cpu", Count: 4}},
		GrpTRESMins: []client.TRES{{Type: "cpu", Count: 600}, {Type: "gres", Name: "gpu", Count: 300}},
	}
	// The member inherits the account's QoS.
	if len(got) != 1 || !reflect.DeepEqual(got[0].Limits, want) || got[0].QoS != nil {
		t.Fatalf("associations = %+v, want limits %+v and no QoS", got, want)
	}
}

func TestAllocationChangeWritesAccountLimitsAndQoS(t *testing.T) {
	stored := &fakeLimits{
		limits: map[string][]limits.ResourceLimit{"alloc-1": {{TRES: "cpu", GrpTRES: ptr(100)}}},
		grants: map[string][]string{"alloc-1": {"high", "normal"}},
	}
	slurm := &fakeSlurmClient{}
	sub := NewAssociationSubscriber(slurm, nil, coreMock(mockOpts{}), stored, 0, 0)

	if err := sub.handleComputeAllocationUpdated(context.Background(), models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive}); err != nil {
		t.Fatalf("allocation: %v", err)
	}

	want := []client.Association{{Account: "test-alloc", Cluster: "testcluster", QoS: []string{"high", "normal"}, DefaultQoS: "high", Limits: client.AssocLimits{
		GrpTRES: []client.TRES{{Type: "cpu", Count: 100}},
	}}}
	if got := slurm.all(); !reflect.DeepEqual(got, want) {
		t.Fatalf("associations = %+v, want %+v", got, want)
	}
}

// Make sure each resource's SUs cap its TRES in minutes, 0 SUs caps at 0, and resources of one TRES share a cap.
func TestAccountCapsEachTRESAtItsResourceSUs(t *testing.T) {
	core := coreMock(mockOpts{
		resources: []models.ComputeAllocationResource{
			{ID: "cpu", ResourceType: "cpu"}, {ID: "gpu-a", ResourceType: "gres/gpu"}, {ID: "gpu-b", ResourceType: "gres/gpu"}, {ID: "energy", ResourceType: "energy"},
		},
		mappings: []models.ComputeAllocationResourceMapping{
			{ComputeAllocationResourceID: "cpu", ResourceAmount: 100}, {ComputeAllocationResourceID: "gpu-a", ResourceAmount: 10},
			{ComputeAllocationResourceID: "gpu-b", ResourceAmount: 5}, {ComputeAllocationResourceID: "energy"},
		},
	})
	stored := &fakeLimits{}
	slurm := &fakeSlurmClient{}

	if err := NewAssociationSubscriber(slurm, nil, core, stored, 0, 0).handleComputeAllocationResourceMappingDeleted(context.Background(), models.ComputeAllocationResourceMapping{ComputeAllocationID: "alloc-1"}); err != nil {
		t.Fatalf("mapping: %v", err)
	}

	want := []client.TRES{{Type: "cpu", Count: 6000}, {Type: "energy", Count: 0}, {Type: "gres", Name: "gpu", Count: 900}}
	if got := slurm.all(); len(got) != 1 || !reflect.DeepEqual(got[0].Limits.GrpTRESMins, want) {
		t.Fatalf("associations = %+v, want GrpTRESMins %+v", got, want)
	}
}
