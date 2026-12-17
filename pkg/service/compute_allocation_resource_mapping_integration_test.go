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
	"database/sql"
	"errors"
	"fmt"
	"slices"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/apache/airavata-custos/pkg/models"
)

// Make sure setting resources attaches the new ones, detaches the dropped ones but keeps their ended periods, and refuses
// another cluster's resource.
func TestSetAllocationResources_ReplacesTheSet(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	pi := seedUser(t, database, fmt.Sprintf("grant-%s@example.edu", uuid.NewString()))
	clusterID, allocID := newClusterAllocation(t, svc, pi)
	otherCluster, _ := newClusterAllocation(t, svc, pi)

	resource := func(cluster string) string {
		res, err := svc.CreateComputeClusterResource(ctx(), &models.ComputeClusterResource{
			Name: "r-" + uuid.NewString()[:8], ResourceType: "slurm", ComputeClusterID: cluster,
		})
		if err != nil {
			t.Fatalf("create resource: %v", err)
		}
		return res.ID
	}
	a, b, c, foreign := resource(clusterID), resource(clusterID), resource(clusterID), resource(otherCluster)
	start, end := time.Now(), time.Now().AddDate(1, 0, 0)
	ended, err := svc.AttachResourceToAllocation(ctx(), allocID, a, 10, start.AddDate(0, 0, -30), start.AddDate(0, 0, -10))
	if err != nil {
		t.Fatalf("attach ended period: %v", err)
	}

	if err := svc.SetAllocationResources(ctx(), allocID, []string{a, b}, nil, start, end); err != nil {
		t.Fatalf("first set: %v", err)
	}
	if err := svc.SetAllocationResources(ctx(), allocID, []string{b, c}, nil, start, end); err != nil {
		t.Fatalf("second set: %v", err)
	}
	if err := svc.SetAllocationResources(ctx(), allocID, []string{foreign}, nil, start, end); !errors.Is(err, ErrInvalidInput) {
		t.Errorf("another cluster's resource: got %v, want ErrInvalidInput", err)
	}
	attached, err := svc.ListResourcesForAllocation(ctx(), allocID)
	if err != nil {
		t.Fatalf("list resources: %v", err)
	}
	got := map[string]bool{}
	for _, r := range attached {
		got[r.ID] = true
	}
	if len(got) != 2 || !got[b] || !got[c] {
		t.Errorf("attached: got %v, want %s and %s", got, b, c)
	}
	mappings, err := svc.ListResourceMappingsForAllocation(ctx(), allocID)
	if err != nil {
		t.Fatalf("list mappings: %v", err)
	}
	if !slices.ContainsFunc(mappings, func(m models.ComputeAllocationResourceMapping) bool { return m.ID == ended.ID }) {
		t.Errorf("ended period %s of the dropped resource was deleted", ended.ID)
	}
}

// Make sure an update that moves a period into the pair's next period is refused.
func TestUpdateAllocationResourceMappingTx_RefusesOverlap(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	pi := seedUser(t, database, fmt.Sprintf("overlap-%s@example.edu", uuid.NewString()))
	clusterID, allocID := newClusterAllocation(t, svc, pi)
	res, err := svc.CreateComputeClusterResource(ctx(), &models.ComputeClusterResource{
		Name: "r-" + uuid.NewString()[:8], ResourceType: "slurm", ComputeClusterID: clusterID,
	})
	if err != nil {
		t.Fatalf("create resource: %v", err)
	}
	day := time.Now().Truncate(24 * time.Hour)
	first, err := svc.AttachResourceToAllocation(ctx(), allocID, res.ID, 10, day.AddDate(0, 0, -10), day.AddDate(0, 0, 10))
	if err != nil {
		t.Fatalf("attach first: %v", err)
	}
	if _, err := svc.AttachResourceToAllocation(ctx(), allocID, res.ID, 10, day.AddDate(0, 0, 11), day.AddDate(0, 0, 30)); err != nil {
		t.Fatalf("attach second: %v", err)
	}

	err = svc.inTx(ctx(), func(tx *sql.Tx) error {
		next := *first
		next.EndTime = day.AddDate(0, 0, 20)
		_, err := svc.UpdateAllocationResourceMappingTx(ctx(), tx, first, &next, mappingAdjustment)
		return err
	})
	if !errors.Is(err, ErrInvalidInput) {
		t.Errorf("overlapping update: got %v, want ErrInvalidInput", err)
	}
}

// Make sure setting a resource whose only period has ended attaches a new period with its SUs.
func TestSetAllocationResources_RenewsAnEndedResource(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	pi := seedUser(t, database, fmt.Sprintf("renew-%s@example.edu", uuid.NewString()))
	clusterID, allocID := newClusterAllocation(t, svc, pi)
	res, err := svc.CreateComputeClusterResource(ctx(), &models.ComputeClusterResource{
		Name: "r-" + uuid.NewString()[:8], ResourceType: "slurm", ComputeClusterID: clusterID,
	})
	if err != nil {
		t.Fatalf("create resource: %v", err)
	}
	day := time.Now().Truncate(24 * time.Hour)
	if _, err := svc.AttachResourceToAllocation(ctx(), allocID, res.ID, 10, day.AddDate(0, 0, -30), day.AddDate(0, 0, -10)); err != nil {
		t.Fatalf("attach ended period: %v", err)
	}

	if err := svc.SetAllocationResources(ctx(), allocID, []string{res.ID}, map[string]int64{res.ID: 500}, day, day.AddDate(1, 0, 0)); err != nil {
		t.Fatalf("set resources: %v", err)
	}
	alloc, err := svc.GetComputeAllocation(ctx(), allocID)
	if err != nil {
		t.Fatalf("get allocation: %v", err)
	}
	if alloc.SUAmount != 500 {
		t.Errorf("su_amount: got %d, want 500", alloc.SUAmount)
	}
}
