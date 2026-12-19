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

package handler

import (
	"context"
	"database/sql"
	"strings"
	"testing"

	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/model"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/jmoiron/sqlx"
)

// Custos serves both resource provider setups: one AMIE resource for the whole cluster, split only inside Custos,
// and one AMIE resource per cluster resource, each granted and joined on its own.

// seedResources adds the cluster's catalog resources.
func seedResources(t *testing.T, database *sqlx.DB, names ...string) {
	t.Helper()
	svc := newTestCoreService(database)
	for _, name := range names {
		if _, err := svc.CreateComputeClusterResource(context.Background(), &models.ComputeClusterResource{
			Name: name, ResourceType: "slurm", ComputeClusterID: testClusterID,
		}); err != nil {
			t.Fatalf("seed catalog resource %s: %v", name, err)
		}
	}
}

// deliver handles one packet in its own tx.
func deliver(t *testing.T, database *sqlx.DB, h interface {
	Handle(context.Context, *sql.Tx, map[string]any, *model.Packet, string) error
}, packetType string, body map[string]any) {
	t.Helper()
	pkt := insertPacket(t, database, packetType, body)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	}); err != nil {
		t.Fatalf("%s %v: %v", packetType, body["ResourceList"], err)
	}
}

// projectPacket is a request_project_create for one AMIE resource.
func projectPacket(resource, allocationType, sus string) map[string]any {
	body := baseRPCBody()
	body["ResourceList"], body["AllocationType"], body["ServiceUnitsAllocated"] = []any{resource}, allocationType, sus
	return body
}

// accountPacket is a request_account_create for one AMIE resource of the seeded project.
func accountPacket(database *sqlx.DB, t *testing.T, resource string) map[string]any {
	var projectID string
	if err := database.Get(&projectID, "SELECT id FROM projects LIMIT 1"); err != nil {
		t.Fatalf("read project id: %v", err)
	}
	body := baseRACBody()
	body["ProjectID"], body["ResourceList"] = projectID, []any{resource}
	return body
}

// allocationSUs returns the allocation's SUs and its mappings' SUs by resource name.
func allocationSUs(t *testing.T, database *sqlx.DB) (float64, string) {
	t.Helper()
	var total float64
	if err := database.Get(&total, "SELECT su_amount FROM compute_allocations"); err != nil {
		t.Fatalf("read allocation: %v", err)
	}
	var mappings []string
	if err := database.Select(&mappings, `SELECT r.name || '=' || m.su_amount FROM compute_allocation_resource_mappings m
		JOIN compute_cluster_resources r ON r.id = m.compute_cluster_resource_id ORDER BY r.name`); err != nil {
		t.Fatalf("read mappings: %v", err)
	}
	return total, strings.Join(mappings, ",")
}

// memberQuotas lists each member's quotas as email:resource=SUs.
func memberQuotas(t *testing.T, database *sqlx.DB) string {
	t.Helper()
	var quotas []string
	if err := database.Select(&quotas, `SELECT u.email || ':' || r.name || '=' || q.su_amount FROM compute_allocation_membership_resource_quotas q
		JOIN compute_cluster_resources r ON r.id = q.compute_cluster_resource_id
		JOIN compute_allocation_memberships m ON m.id = q.compute_allocation_membership_id
		JOIN users u ON u.id = m.user_id ORDER BY 1`); err != nil {
		t.Fatalf("read quotas: %v", err)
	}
	return strings.Join(quotas, ",")
}

// One AMIE resource stands for every cluster resource: the allocation holds the SUs, with no resource mappings,
// and its members draw on the whole pool.
func TestResourceProvider_OneAMIEResourceForTheCluster(t *testing.T) {
	database := setupTestDB(t)
	seedResources(t, database, "gpu-b200", "gpu-rtxpro")
	aliases := map[string][]string{"cluster.access-ci.org": {"gpu-b200", "gpu-rtxpro"}}
	svc, audit := newTestCoreService(database), newTestAuditService(database)
	projects := NewRequestProjectCreateHandler(svc, testClusterID, &fakeAmieClient{}, audit, aliases)
	accounts := NewRequestAccountCreateHandler(svc, testClusterID, &fakeAmieClient{}, audit, aliases)

	deliver(t, database, projects, "request_project_create", projectPacket("cluster.access-ci.org", "new", "1000"))
	deliver(t, database, projects, "request_project_create", projectPacket("cluster.access-ci.org", "supplement", "500"))
	deliver(t, database, accounts, "request_account_create", accountPacket(database, t, "cluster.access-ci.org"))

	if total, mappings := allocationSUs(t, database); total != 1500 || mappings != "" {
		t.Errorf("allocation: got %g SUs with mappings %q, want 1500 with none", total, mappings)
	}
	if got := countRows(t, database, "compute_allocation_memberships"); got != 2 {
		t.Errorf("memberships: got %d, want the PI and the member", got)
	}
	if got := memberQuotas(t, database); got != "" {
		t.Errorf("quotas: got %q, want none, so the member draws on the pool", got)
	}
}

// Each AMIE resource is a cluster resource: the allocation holds the packets' sum, each resource's mapping holds its
// packets' SUs, moved by their allocation types, and the PI and each member join only the resources they were added on.
func TestResourceProvider_OneAMIEResourcePerClusterResource(t *testing.T) {
	database := setupTestDB(t)
	seedResources(t, database, "cpu.access-ci.org", "gpu.access-ci.org")
	svc, audit := newTestCoreService(database), newTestAuditService(database)
	projects := NewRequestProjectCreateHandler(svc, testClusterID, &fakeAmieClient{}, audit, nil)
	accounts := NewRequestAccountCreateHandler(svc, testClusterID, &fakeAmieClient{}, audit, nil)

	for _, step := range []struct {
		resource, allocationType, sus string
		total                         float64
		mappings                      string
	}{
		{"cpu.access-ci.org", "new", "1000", 1000, "cpu.access-ci.org=1000"},
		{"gpu.access-ci.org", "new", "500", 1500, "cpu.access-ci.org=1000,gpu.access-ci.org=500"},
		{"cpu.access-ci.org", "supplement", "200", 1700, "cpu.access-ci.org=1200,gpu.access-ci.org=500"},
		{"gpu.access-ci.org", "transfer", "-100", 1600, "cpu.access-ci.org=1200,gpu.access-ci.org=400"},
		{"gpu.access-ci.org", "renewal", "800", 2000, "cpu.access-ci.org=1200,gpu.access-ci.org=800"},
		{"cpu.access-ci.org", "extension", "0", 2000, "cpu.access-ci.org=1200,gpu.access-ci.org=800"},
	} {
		deliver(t, database, projects, "request_project_create", projectPacket(step.resource, step.allocationType, step.sus))
		if total, mappings := allocationSUs(t, database); total != step.total || mappings != step.mappings {
			t.Errorf("after %s %s %s: got %g SUs with %q, want %g with %q",
				step.allocationType, step.resource, step.sus, total, mappings, step.total, step.mappings)
		}
	}

	deliver(t, database, accounts, "request_account_create", accountPacket(database, t, "gpu.access-ci.org"))
	want := "pat.first@baseline.example.edu:cpu.access-ci.org=0,pat.first@baseline.example.edu:gpu.access-ci.org=0," +
		"sam.userman@user.example.edu:gpu.access-ci.org=0"
	if got := memberQuotas(t, database); got != want {
		t.Errorf("quotas: got %q, want %q", got, want)
	}
}
