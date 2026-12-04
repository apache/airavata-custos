//go:build integration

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

package service

import (
	"errors"
	"fmt"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/apache/airavata-custos/pkg/models"
)

// Make sure resource limits set, validate and round-trip on a cluster, an allocation and a member.
func TestResourceLimits_SetAndValidate(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	pi := seedUser(t, database, fmt.Sprintf("limits-%s@example.edu", uuid.NewString()))
	clusterID, allocID := newClusterAllocation(t, svc, pi)
	member, err := svc.CreateComputeAllocationMembership(ctx(), &models.ComputeAllocationMembership{ComputeAllocationID: allocID, UserID: pi})
	if err != nil {
		t.Fatalf("create membership: %v", err)
	}

	cpus, minutes, negative := int64(8), int64(120), int64(-1)
	if _, err := svc.SetComputeAllocationResourceLimits(ctx(), allocID, []models.ResourceLimit{{ResourceType: "cpu", Limit: &negative}}); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("negative allocation limit: got %v, want ErrInvalidInput", err)
	}
	repeated := []models.ResourceLimit{{ResourceType: "cpu", Limit: &cpus}, {ResourceType: "cpu", MaxPerJob: &cpus}}
	if _, err := svc.SetComputeAllocationMembershipResourceLimits(ctx(), member.ID, repeated); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("repeated resource type: got %v, want ErrInvalidInput", err)
	}

	memberLimits := []models.ResourceLimit{{ResourceType: "cpu", Limit: &cpus}}
	if _, err := svc.SetComputeAllocationMembershipResourceLimits(ctx(), member.ID, memberLimits); err != nil {
		t.Fatalf("set member limits: %v", err)
	}
	if rows, err := svc.ListMembersForAllocation(ctx(), allocID); err != nil || len(rows) != 1 || !reflect.DeepEqual(rows[0].ResourceLimits, memberLimits) {
		t.Errorf("member limits: got %+v, %v, want %+v", rows, err, memberLimits)
	}
	if got, err := svc.UpdateComputeAllocationMembership(ctx(), &models.ComputeAllocationMembership{ID: member.ID}); err != nil || !reflect.DeepEqual(got.ResourceLimits, memberLimits) {
		t.Errorf("member update keeps limits: got %+v, %v", got, err)
	}

	allocLimits := []models.ResourceLimit{{ResourceType: "cpu", Limit: &cpus, MaxMinutes: &minutes}}
	if _, err := svc.SetComputeAllocationResourceLimits(ctx(), allocID, allocLimits); err != nil {
		t.Fatalf("set allocation limits: %v", err)
	}
	if got, err := svc.GetComputeAllocation(ctx(), allocID); err != nil || !reflect.DeepEqual(got.ResourceLimits, allocLimits) {
		t.Errorf("allocation limits: got %+v (err %v), want %+v", got, err, allocLimits)
	}

	clusterLimits := []models.ResourceLimit{{ResourceType: "cpu", Limit: &cpus}}
	if _, err := svc.SetComputeClusterResourceLimits(ctx(), clusterID, clusterLimits); err != nil {
		t.Fatalf("set cluster limits: %v", err)
	}
	if got, err := svc.GetComputeCluster(ctx(), clusterID); err != nil || !reflect.DeepEqual(got.ResourceLimits, clusterLimits) {
		t.Errorf("cluster limits: got %+v (err %v), want %+v", got, err, clusterLimits)
	}
}
