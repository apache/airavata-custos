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

func TestMemberAssociationCarriesLimits(t *testing.T) {
	core := coreMock(mockOpts{provisionedAt: ago(time.Minute)})
	stored := &fakeLimits{
		limits: map[string][]limits.ResourceLimit{"mem-1": {{TRES: "cpu", GrpTRES: new(int64(4))}}},
		grants: map[string][]string{"alloc-1": {"high", "normal"}},
	}
	slurm := &fakeSlurmClient{}
	sub := NewAssociationSubscriber(slurm, nil, core, stored, 0, 0)

	if err := sub.handleComputeAllocationMembershipUpdated(context.Background(), testMembership()); err != nil {
		t.Fatalf("handle: %v", err)
	}

	got := slurm.all()
	want := client.AssocLimits{GrpTRES: []client.TRES{{Type: "cpu", Count: 4}}}
	// The member inherits the account's QoS.
	if len(got) != 1 || !reflect.DeepEqual(got[0].Limits, want) || got[0].QoS != nil {
		t.Fatalf("associations = %+v, want limits %+v and no QoS", got, want)
	}
}

func TestAllocationChangeWritesAccountLimitsAndQoS(t *testing.T) {
	stored := &fakeLimits{
		limits: map[string][]limits.ResourceLimit{"alloc-1": {{TRES: "cpu", GrpTRES: new(int64(100))}}},
		grants: map[string][]string{"alloc-1": {"high", "normal"}},
	}
	slurm := &fakeSlurmClient{}
	sub := NewAssociationSubscriber(slurm, nil, coreMock(mockOpts{}), stored, 0, 0)

	if err := sub.handleComputeAllocationUpdated(context.Background(), models.ComputeAllocation{ID: "alloc-1", Name: "test-alloc", ComputeClusterID: "cluster-1", Status: models.ComputeAllocationActive}); err != nil {
		t.Fatalf("allocation: %v", err)
	}

	want := []client.Association{{Account: "test-alloc", Cluster: "testcluster", QoS: []string{"high", "normal"}, DefaultQoS: "high", Limits: client.AssocLimits{
		GrpTRES: []client.TRES{{Type: "cpu", Count: 100}}, GrpTRESMins: []client.TRES{{Type: "billing", Count: 0}},
	}}}
	if got := slurm.all(); !reflect.DeepEqual(got, want) {
		t.Fatalf("associations = %+v, want %+v", got, want)
	}
}

// Make sure the mapped SUs add up to one cap on billing in minutes, and the account's other caps are kept.
func TestAccountCapsBillingAtTheMappedSUs(t *testing.T) {
	core := coreMock(mockOpts{mappings: []models.ComputeAllocationResourceMapping{{SUAmount: 100}, {SUAmount: 10}, {SUAmount: 5}, {}}})
	slurm := &fakeSlurmClient{existing: []client.Association{{Account: "test-alloc", Cluster: "testcluster",
		Limits: client.AssocLimits{GrpTRESMins: []client.TRES{{Type: "billing", Count: 600}, {Type: "cpu", Count: 5}}}}}}

	if err := NewAssociationSubscriber(slurm, nil, core, &fakeLimits{}, 0, 0).handleComputeAllocationResourceMappingDeleted(context.Background(), models.ComputeAllocationResourceMapping{ComputeAllocationID: "alloc-1"}); err != nil {
		t.Fatalf("mapping: %v", err)
	}

	want := []client.TRES{{Type: "billing", Count: 6900}, {Type: "cpu", Count: 5}}
	if got := slurm.all(); len(got) != 1 || !reflect.DeepEqual(got[0].Limits.GrpTRESMins, want) {
		t.Fatalf("associations = %+v, want GrpTRESMins %+v", got, want)
	}
}
