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

package operations

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/apache/airavata-custos/connectors/COmanage/Identity-Provisioner/internal/client"
	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/models"
)

func TestEnsureAllocationGroup_RemovesExtraAndDuplicateMemberRows(t *testing.T) {
	name := "proj-grant"
	alloc := &models.ComputeAllocation{ID: "alloc-1", Status: models.ComputeAllocationActive, PosixGroup: &name}
	row := func(id, person int) client.CoGroupMemberListOne {
		return client.CoGroupMemberListOne{Id: id, CoGroupId: 55, Person: client.IdentifierParent{Type: "CO", Id: person}, Member: true}
	}
	reg := mockRegistry{members: []client.CoGroupMemberListOne{row(9, 42), row(10, 42), row(11, 7)}}
	srv := mockComanageServer(t, &reg)
	defer srv.Close()
	core := adminCore()
	provisioned := time.Now()
	core.members = []store.ComputeAllocationMembershipWithUser{
		{ComputeAllocationMembership: models.ComputeAllocationMembership{UserID: "user-1", MembershipStatus: models.ComputeAllocationMembershipActive}, ProvisionedAt: &provisioned},
	}
	if err := newOrchestratorForTest(t, srv, core, "").EnsureAllocationGroup(context.Background(), alloc); err != nil {
		t.Fatalf("sync: %v", err)
	}
	if !slices.Equal(reg.deleted, []string{"/co_group_members/10.json", "/co_group_members/11.json"}) || len(reg.posted) != 0 {
		t.Fatalf("deleted %v, posted %v; want rows 10 and 11 deleted, nothing posted", reg.deleted, reg.posted)
	}
	if !slices.Equal(core.markedGroups, []string{"alloc-1"}) {
		t.Fatalf("marked groups %v, want alloc-1 once it holds a member", core.markedGroups)
	}
	var removed []string
	for _, e := range core.auditEvents {
		if e.EventType == "ComanageAllocationGroupMemberRemoved" && e.EntityID == "alloc-1" {
			removed = append(removed, e.Details)
		}
	}
	if !slices.Equal(removed, []string{"group=proj-grant co_person_id=42", "group=proj-grant co_person_id=7"}) {
		t.Fatalf("removal audits %v, want one per deleted row", removed)
	}
}

// The group stays while another allocation shares it, and holds the active one's members.
func TestRemoveAllocationGroup_KeepsGroupARenewalShares(t *testing.T) {
	name := "proj-grant"
	deleted := &models.ComputeAllocation{ID: "alloc-1", ProjectID: "proj", ComputeClusterID: "cluster", Status: models.ComputeAllocationActive, PosixGroup: &name}
	renewal := *deleted
	renewal.ID = "alloc-2"
	ended := *deleted
	ended.ID, ended.Status = "alloc-0", models.ComputeAllocationEnded
	reg := mockRegistry{account: name, userGroup: 55, members: []client.CoGroupMemberListOne{{Id: 9, CoGroupId: 55, Person: client.IdentifierParent{Type: "CO", Id: 42}, Member: true}}}
	srv := mockComanageServer(t, &reg)
	defer srv.Close()
	core := adminCore()
	provisioned := time.Now()
	core.allocations = []models.ComputeAllocation{ended, renewal}
	core.members = []store.ComputeAllocationMembershipWithUser{
		{ComputeAllocationMembership: models.ComputeAllocationMembership{ComputeAllocationID: renewal.ID, UserID: "user-1", MembershipStatus: models.ComputeAllocationMembershipActive}, ProvisionedAt: &provisioned},
	}
	if err := newOrchestratorForTest(t, srv, core, "").RemoveAllocationGroup(context.Background(), deleted); err != nil {
		t.Fatalf("remove: %v", err)
	}
	if len(reg.deleted) != 0 || !slices.Equal(core.markedGroups, []string{"alloc-0"}) {
		t.Fatalf("deleted %v, marked %v; want the group kept with the renewal's member", reg.deleted, core.markedGroups)
	}
}
