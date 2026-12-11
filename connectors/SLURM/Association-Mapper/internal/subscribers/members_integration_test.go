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

func TestHandleComputeAllocationMembershipCreated(t *testing.T) {
	if !operations.IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for compute allocation creation subscription because local SLURM config is not available")
	}

	apiUrl := os.Getenv("TEST_SLURM_API")
	user := os.Getenv("TEST_SLURM_USER")
	token := os.Getenv("TEST_SLURM_TOKEN")
	apiVersion := os.Getenv("TEST_SLURM_API_VERSION")

	client := operations.New(apiUrl, user, token, apiVersion)

	clusterID := "cluster-001"
	clusterName := "artisan"
	computeAllocationID := "compute-allocation-001"
	computeAllocationName := "md-allocation"
	partitionName := "compute"
	allocationResourceId := "allocation-resource-001"
	//allocationMappingId := "allocation-mapping-001"
	orgName := "Georgia Institute of Technology"
	localUsername := "testuser" // testuser, testuser2, and testuser3 are the 3 users in the test cluster

	client.CreateAccount(operations.Account{
		Name:         computeAllocationName,
		Description:  "Test account for integration testing",
		Organization: orgName,
	}, clusterName)

	client.UpsertAssociation(operations.Association{
		Account:   computeAllocationName,
		Cluster:   clusterName,
		Partition: partitionName,
		Limits: operations.AssocLimits{
			GrpTRES: []operations.TRES{
				{
					Type:  "cpu",
					Count: 100,
				},
			},
			GrpTRESMins: []operations.TRES{
				{
					Type:  "cpu",
					Count: 1000,
				},
			},
		},
	})

	defer client.DeleteAccount(computeAllocationName)

	auditEvents := make([]*models.AuditEvent, 0)

	mockCoreService := &service.CoreServiceMock{
		GetComputeClusterFunc: func(ctx context.Context, clusterID string) (*models.ComputeCluster, error) {
			return &models.ComputeCluster{ID: clusterID, Name: clusterName}, nil
		},
		GetProjectFunc: func(ctx context.Context, id string) (*models.Project, error) {
			return &models.Project{ID: id, Title: "PROJ001", Status: "ACTIVE"}, nil
		},
		GetUserFunc: func(ctx context.Context, id string) (*models.User, error) {
			return &models.User{ID: id, OrganizationID: "GATECH"}, nil
		},
		GetOrganizationFunc: func(ctx context.Context, id string) (*models.Organization, error) {
			return &models.Organization{ID: id, Name: orgName}, nil
		},
		CreateAuditEventFunc: func(ctx context.Context, event *models.AuditEvent) (*models.AuditEvent, error) {
			auditEvents = append(auditEvents, event)
			return event, nil
		},
		GetComputeAllocationFunc: func(ctx context.Context, id string) (*models.ComputeAllocation, error) {
			return &models.ComputeAllocation{ID: id, Name: computeAllocationName, ComputeClusterID: clusterID}, nil
		},
		GetComputeAllocationResourceFunc: func(ctx context.Context, id string) (*models.ComputeAllocationResource, error) {
			return &models.ComputeAllocationResource{ID: id, Name: partitionName, ResourceType: "cpu", ResourceAmount: 1000}, nil
		},
		ListAllAuditEventsFunc: func(ctx context.Context) ([]*models.AuditEvent, error) {
			return auditEvents, nil
		},
		GetComputeClusterUserByPairFunc: func(ctx context.Context, clusterID, userID string) (*models.ComputeClusterUser, error) {
			return &models.ComputeClusterUser{ID: "csu-001", LocalUsername: localUsername}, nil
		},
		ListResourcesForAllocationFunc: func(ctx context.Context, allocationID string) ([]models.ComputeAllocationResource, error) {
			return []models.ComputeAllocationResource{
				{ID: allocationResourceId, Name: partitionName, ResourceType: "cpu", ResourceAmount: 1000},
			}, nil
		},
	}

	// In the test cluster, there are 3 users: testuser, testuser2, and testuser3

	membership := &models.ComputeAllocationMembership{
		ID:                  "membership-001",
		UserID:              "user-001",
		ComputeAllocationID: computeAllocationID,
		MembershipStatus:    models.ComputeAllocationMembershipActive,
	}
	associationSubscriber := NewAssociationSubscriber(client, nil, mockCoreService, 0, 0)
	associationSubscriber.handleComputeAllocationMembershipCreated(context.Background(), *membership)

	if len(auditEvents) != 1 {
		t.Fatalf("Expected 1 audit event, but got %d", len(auditEvents))
	}

	if auditEvents[0].EventType != "ComputeAllocationMembershipCreationSucceeded" {
		t.Fatalf("Expected audit event type 'ComputeAllocationMembershipCreationSucceeded', but got '%s'", auditEvents[0].EventType)
	}
}

func TestHandleComputeAllocationMembershipResourceQuotaCreated(t *testing.T) {
	if !operations.IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for compute allocation membership resource quota creation subscription because local SLURM config is not available")
	}

	apiUrl := os.Getenv("TEST_SLURM_API")
	user := os.Getenv("TEST_SLURM_USER")
	token := os.Getenv("TEST_SLURM_TOKEN")
	apiVersion := os.Getenv("TEST_SLURM_API_VERSION")

	client := operations.New(apiUrl, user, token, apiVersion)

	clusterID := "cluster-001"
	clusterName := "artisan"
	computeAllocationID := "compute-allocation-001"
	computeAllocationName := "md-allocation"
	partitionName := "compute"
	allocationResourceId := "allocation-resource-001"
	//allocationMappingId := "allocation-mapping-001"
	orgName := "Georgia Institute of Technology"
	localUsername := "testuser" // testuser, testuser2, and testuser3 are the 3 users in the test cluster

	client.CreateAccount(operations.Account{
		Name:         computeAllocationName,
		Description:  "Test account for integration testing",
		Organization: orgName,
	}, clusterName)

	client.UpsertAssociation(operations.Association{
		Account:   computeAllocationName,
		Cluster:   clusterName,
		Partition: partitionName,
		Limits: operations.AssocLimits{
			GrpTRES: []operations.TRES{
				{
					Type:  "cpu",
					Count: 10,
				},
			},
			GrpTRESMins: []operations.TRES{
				{
					Type:  "cpu",
					Count: 2,
				},
			},
		},
	})

	defer client.DeleteAccount(computeAllocationName)

	baseAssociation := operations.Association{
		Account:   computeAllocationName,
		Cluster:   clusterName,
		Partition: partitionName,
		User:      localUsername,
	}

	err := client.UpsertAssociation(baseAssociation)
	if err != nil {
		t.Fatalf("Failed to upsert association: %v", err)
	}

	auditEvents := make([]*models.AuditEvent, 0)

	mockCoreService := &service.CoreServiceMock{
		GetComputeClusterFunc: func(ctx context.Context, clusterID string) (*models.ComputeCluster, error) {
			return &models.ComputeCluster{ID: clusterID, Name: clusterName}, nil
		},
		GetProjectFunc: func(ctx context.Context, id string) (*models.Project, error) {
			return &models.Project{ID: id, Title: "PROJ001", Status: "ACTIVE"}, nil
		},
		GetUserFunc: func(ctx context.Context, id string) (*models.User, error) {
			return &models.User{ID: id, OrganizationID: "GATECH"}, nil
		},
		GetOrganizationFunc: func(ctx context.Context, id string) (*models.Organization, error) {
			return &models.Organization{ID: id, Name: orgName}, nil
		},
		CreateAuditEventFunc: func(ctx context.Context, event *models.AuditEvent) (*models.AuditEvent, error) {
			auditEvents = append(auditEvents, event)
			return event, nil
		},
		GetComputeAllocationFunc: func(ctx context.Context, id string) (*models.ComputeAllocation, error) {
			return &models.ComputeAllocation{ID: id, Name: computeAllocationName, ComputeClusterID: clusterID}, nil
		},
		GetComputeAllocationResourceFunc: func(ctx context.Context, id string) (*models.ComputeAllocationResource, error) {
			return &models.ComputeAllocationResource{ID: id, Name: partitionName, ResourceType: "cpu", ResourceAmount: 1000}, nil
		},
		ListAllAuditEventsFunc: func(ctx context.Context) ([]*models.AuditEvent, error) {
			return auditEvents, nil
		},
		GetComputeClusterUserByPairFunc: func(ctx context.Context, clusterID, userID string) (*models.ComputeClusterUser, error) {
			return &models.ComputeClusterUser{ID: "csu-001", LocalUsername: localUsername}, nil
		},
		ListResourcesForAllocationFunc: func(ctx context.Context, allocationID string) ([]models.ComputeAllocationResource, error) {
			return []models.ComputeAllocationResource{
				{ID: allocationResourceId, Name: partitionName, ResourceType: "cpu", ResourceAmount: 1000},
			}, nil
		},
		GetComputeAllocationMembershipFunc: func(ctx context.Context, id string) (*models.ComputeAllocationMembership, error) {
			return &models.ComputeAllocationMembership{
				ID:                  "membership-001",
				UserID:              "user-001",
				ComputeAllocationID: computeAllocationID,
				MembershipStatus:    models.ComputeAllocationMembershipActive,
			}, nil
		},
	}

	quota := &models.ComputeAllocationMembershipResourceQuota{
		ID:                            "quota-001",
		ComputeAllocationMembershipID: "membership-001",
		ComputeAllocationResourceID:   allocationResourceId,
		ResourceAmount:                1,
	}

	associationSubscriber := NewAssociationSubscriber(client, nil, mockCoreService, 0, 0)

	associationSubscriber.handleComputeAllocationMembershipResourceQuotaCreated(context.Background(), *quota)

	if len(auditEvents) != 1 {
		t.Fatalf("Expected 1 audit event, but got %d", len(auditEvents))
	}

	if auditEvents[0].EventType != "ComputeAllocationMembershipResourceQuotaCreationSucceeded" {
		t.Fatalf("Expected audit event type 'ComputeAllocationMembershipResourceQuotaCreationSucceeded', but got '%s'", auditEvents[0].EventType)
	}
}
