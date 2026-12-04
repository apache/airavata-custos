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
	operations "github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
	"os"
	"testing"
)

func TestHandleComputeAllocationCreated(t *testing.T) {
	if !operations.IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for compute allocation creation subscription because local SLURM config is not available")
	}

	apiUrl := os.Getenv("TEST_SLURM_API")
	user := os.Getenv("TEST_SLURM_USER")
	token := os.Getenv("TEST_SLURM_TOKEN")
	apiVersion := os.Getenv("TEST_SLURM_API_VERSION")

	client := operations.New(apiUrl, user, token, apiVersion)

	auditEvents := make([]*models.AuditEvent, 0)

	mockCoreService := &service.CoreServiceMock{
		GetComputeClusterFunc: func(ctx context.Context, clusterID string) (*models.ComputeCluster, error) {
			return &models.ComputeCluster{ID: clusterID, Name: "artisan"}, nil
		},
		GetProjectFunc: func(ctx context.Context, id string) (*models.Project, error) {
			return &models.Project{ID: id, Title: "sample_project", Status: "ACTIVE"}, nil
		},
		GetUserFunc: func(ctx context.Context, id string) (*models.User, error) {
			return &models.User{ID: id, OrganizationID: "test_org_id"}, nil
		},
		GetOrganizationFunc: func(ctx context.Context, id string) (*models.Organization, error) {
			return &models.Organization{ID: id, Name: "test_org"}, nil
		},
		CreateAuditEventFunc: func(ctx context.Context, event *models.AuditEvent) (*models.AuditEvent, error) {
			t.Logf("Audit event created: %+v\n", event)
			auditEvents = append(auditEvents, event)
			return event, nil
		},
	}

	withAppliedStates(mockCoreService, nil)
	associationSubscriber := NewAssociationSubscriber(client, nil, mockCoreService, fakeQoSGrants{}, 0, 0)

	computeAccount := models.ComputeAllocation{
		ID:               "test_compute_account_id",
		Name:             "test_compute_account",
		ProjectID:        "test_project_id",
		ComputeClusterID: "test_cluster_id",
	}

	associationSubscriber.handleComputeAllocationCreated(context.Background(), computeAccount)

	if len(auditEvents) == 0 {
		t.Errorf("Expected at least one audit event, but got none")
	}

	if len(auditEvents) > 0 {
		lastEvent := auditEvents[len(auditEvents)-1]
		if lastEvent.EventType != "ComputeAllocationCreationSucceeded" {
			t.Errorf("Expected audit event type 'ComputeAllocationCreationSucceeded', got '%s'", lastEvent.EventType)
		}
		if lastEvent.EntityID != computeAccount.ID {
			t.Errorf("Expected audit event EntityID '%s', got '%s'", computeAccount.ID, lastEvent.EntityID)
		}
	}

	client.DeleteAccount(computeAccount.Name) // clean up after test

}

func TestHandleComputeAllocationCreatedWrongCluster(t *testing.T) {
	if !operations.IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for compute allocation creation subscription because local SLURM config is not available")
	}

	apiUrl := os.Getenv("TEST_SLURM_API")
	user := os.Getenv("TEST_SLURM_USER")
	token := os.Getenv("TEST_SLURM_TOKEN")
	apiVersion := os.Getenv("TEST_SLURM_API_VERSION")

	client := operations.New(apiUrl, user, token, apiVersion)

	auditEvents := make([]*models.AuditEvent, 0)

	mockCoreService := &service.CoreServiceMock{
		GetComputeClusterFunc: func(ctx context.Context, clusterID string) (*models.ComputeCluster, error) {
			return &models.ComputeCluster{ID: clusterID, Name: "wrong_cluster_name"}, nil
		},
		GetProjectFunc: func(ctx context.Context, id string) (*models.Project, error) {
			return &models.Project{ID: id, Title: "sample_project", Status: "ACTIVE"}, nil
		},
		GetUserFunc: func(ctx context.Context, id string) (*models.User, error) {
			return &models.User{ID: id, OrganizationID: "test_org_id"}, nil
		},
		GetOrganizationFunc: func(ctx context.Context, id string) (*models.Organization, error) {
			return &models.Organization{ID: id, Name: "test_org"}, nil
		},
		CreateAuditEventFunc: func(ctx context.Context, event *models.AuditEvent) (*models.AuditEvent, error) {
			t.Logf("Audit event created: %+v\n", event)
			auditEvents = append(auditEvents, event)
			return event, nil
		},
	}

	withAppliedStates(mockCoreService, nil)
	associationSubscriber := NewAssociationSubscriber(client, nil, mockCoreService, fakeQoSGrants{}, 0, 0)

	computeAccount := models.ComputeAllocation{
		ID:               "test_compute_account_id",
		Name:             "test_compute_account",
		ProjectID:        "test_project_id",
		ComputeClusterID: "test_cluster_id",
	}

	associationSubscriber.handleComputeAllocationCreated(context.Background(), computeAccount)

	if len(auditEvents) == 0 {
		t.Errorf("Expected at least one audit event, but got none")
	}

	if len(auditEvents) > 0 {
		lastEvent := auditEvents[len(auditEvents)-1]
		if lastEvent.EventType != "ComputeAllocationCreationFailed" {
			t.Errorf("Expected audit event type 'ComputeAllocationCreationFailed', got '%s'", lastEvent.EventType)
		}
		if lastEvent.EntityID != computeAccount.ID {
			t.Errorf("Expected audit event EntityID '%s', got '%s'", computeAccount.ID, lastEvent.EntityID)
		}
	}

	client.DeleteAccount(computeAccount.Name) // clean up after test
}

// Make sure an allocation's TRES limits reach its SLURM account and a dropped one is cleared.
func TestWriteAccountSyncsResourceLimits(t *testing.T) {
	if !operations.IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for account TRES limits because local SLURM config is not available")
	}
	client := operations.New(os.Getenv("TEST_SLURM_API"), os.Getenv("TEST_SLURM_USER"), os.Getenv("TEST_SLURM_TOKEN"), os.Getenv("TEST_SLURM_API_VERSION"))
	const clusterName, accountName = "artisan", "md-allocation"
	defer client.DeleteAccount(accountName)
	defer client.DeleteAssociation(operations.AssocFilter{Account: accountName})

	allocation := models.ComputeAllocation{ID: "alloc-1", Name: accountName, ProjectID: "project-1", ComputeClusterID: "cluster-1",
		ResourceLimits: []models.ResourceLimit{{ResourceType: "cpu", Limit: ptr(10), MaxMinutes: ptr(100), MaxPerJob: ptr(4)}}}
	core := withAppliedStates(&service.CoreServiceMock{
		GetComputeClusterFunc: func(context.Context, string) (*models.ComputeCluster, error) {
			return &models.ComputeCluster{ID: "cluster-1", Name: clusterName}, nil
		},
		GetProjectFunc: func(_ context.Context, id string) (*models.Project, error) {
			return &models.Project{ID: id, Status: "ACTIVE"}, nil
		},
		GetUserFunc: func(_ context.Context, id string) (*models.User, error) {
			return &models.User{ID: id, OrganizationID: "org-1"}, nil
		},
		GetOrganizationFunc: func(_ context.Context, id string) (*models.Organization, error) {
			return &models.Organization{ID: id, Name: "test_org"}, nil
		},
		GetComputeAllocationFunc: func(context.Context, string) (*models.ComputeAllocation, error) {
			return &allocation, nil
		},
		CreateAuditEventFunc: func(_ context.Context, e *models.AuditEvent) (*models.AuditEvent, error) { return e, nil },
	}, nil)
	sub := NewAssociationSubscriber(client, nil, core, fakeQoSGrants{}, 0, 0)
	if err := sub.handleComputeAllocationCreated(context.Background(), allocation); err != nil {
		t.Fatalf("create allocation: %v", err)
	}

	for _, limits := range [][]models.ResourceLimit{allocation.ResourceLimits, {{ResourceType: "cpu", Limit: ptr(20)}}} {
		allocation.ResourceLimits = limits
		if err := sub.writeAccount(context.Background(), allocation.ID); err != nil {
			t.Fatalf("write account: %v", err)
		}
	}
	assocs, err := client.ListAssociations(operations.AssocFilter{Account: accountName, Cluster: clusterName})
	if err != nil || len(assocs) == 0 {
		t.Fatalf("list associations: %v %v", assocs, err)
	}
	got := assocs[0].Limits
	if len(got.GrpTRES) != 1 || got.GrpTRES[0].Count != 20 || len(got.GrpTRESMins) != 0 || len(got.MaxTRESPerJob) != 0 {
		t.Fatalf("limits = %+v, want only GrpTRES cpu=20", got)
	}
}

func TestWriteRootAccountSyncsResourceLimits(t *testing.T) {
	if !operations.IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for root TRES limits because local SLURM config is not available")
	}
	client := operations.New(os.Getenv("TEST_SLURM_API"), os.Getenv("TEST_SLURM_USER"), os.Getenv("TEST_SLURM_TOKEN"), os.Getenv("TEST_SLURM_API_VERSION"))
	const clusterName = "artisan"
	cluster := models.ComputeCluster{ID: "cluster-1", Name: clusterName, ResourceLimits: []models.ResourceLimit{{ResourceType: "cpu", Limit: ptr(1000), MaxMinutes: ptr(100000)}}}
	core := withAppliedStates(&service.CoreServiceMock{
		GetComputeClusterFunc: func(context.Context, string) (*models.ComputeCluster, error) { return &cluster, nil },
	}, nil)
	sub := NewAssociationSubscriber(client, nil, core, fakeQoSGrants{}, 0, 0)
	root := func() operations.AssocLimits {
		assocs, err := client.ListAssociations(operations.AssocFilter{Account: "root", Cluster: clusterName})
		if err != nil {
			t.Fatalf("list associations: %v", err)
		}
		for _, a := range assocs {
			if a.User == "" && a.Partition == "" {
				return a.Limits
			}
		}
		t.Fatalf("no root account association in %+v", assocs)
		return operations.AssocLimits{}
	}
	defer func() {
		cluster.ResourceLimits = nil
		if err := sub.writeRootAccount(context.Background(), cluster.ID); err != nil {
			t.Errorf("clear root limits: %v", err)
		}
	}()

	if err := sub.writeRootAccount(context.Background(), cluster.ID); err != nil {
		t.Fatalf("write root account: %v", err)
	}
	cluster.ResourceLimits = []models.ResourceLimit{{ResourceType: "cpu", Limit: ptr(2000)}}
	if err := sub.writeRootAccount(context.Background(), cluster.ID); err != nil {
		t.Fatalf("rewrite root account: %v", err)
	}
	if got := root(); len(got.GrpTRES) != 1 || got.GrpTRES[0].Count != 2000 || len(got.GrpTRESMins) != 0 {
		t.Fatalf("root limits = %+v, want only GrpTRES cpu=2000", got)
	}
}
