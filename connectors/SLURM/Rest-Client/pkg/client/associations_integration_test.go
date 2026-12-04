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

package client

import (
	"os"
	"testing"
)

func TestCreateInvalidAssocation_Integration(t *testing.T) {
	if !IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for association creation because local SLURM config is not available")
	}

	apiUrl := os.Getenv("TEST_SLURM_API")
	user := os.Getenv("TEST_SLURM_USER")
	token := os.Getenv("TEST_SLURM_TOKEN")
	apiVersion := os.Getenv("TEST_SLURM_API_VERSION")

	client := New(apiUrl, user, token, apiVersion)

	association := Association{
		Account:   "test_account",
		User:      "test_user",
		Cluster:   "test_cluster",
		Partition: "test_partition",
	}

	err := client.UpsertAssociation(association)
	if err != nil {
		expected := "association not found after upsert"
		if err.Error() != expected {
			t.Fatalf("Unexpected error: got %v, want %v", err.Error(), expected)
		}
	} else {
		t.Fatal("Expected error when creating association with non-existent account, user, cluster, and partition, but got nil")
	}
}

func TestCreateValidAssociation_Integration(t *testing.T) {
	if !IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for association creation because local SLURM config is not available")
	}

	apiUrl := os.Getenv("TEST_SLURM_API")
	user := os.Getenv("TEST_SLURM_USER")
	token := os.Getenv("TEST_SLURM_TOKEN")
	apiVersion := os.Getenv("TEST_SLURM_API_VERSION")

	client := New(apiUrl, user, token, apiVersion)

	CrearteAndValidateAccount(t, client)

	association := Association{
		Account:   "test_account",
		User:      "test_user",
		Cluster:   "artisan",
		Partition: "compute",
	}

	err := client.UpsertAssociation(association)
	if err != nil {
		t.Fatalf("Failed to create association: %v", err)
	}

	assocs, err := client.ListAssociations(AssocFilter{
		Account:   "test_account",
		User:      "test_user",
		Cluster:   "artisan",
		Partition: "compute",
	})
	if err != nil {
		t.Fatalf("Failed to list associations after creation: %v", err)
	}
	if len(assocs) != 1 {
		t.Fatalf("Expected exactly 1 association after creation, but found %d: %+v", len(assocs), assocs)
	}
	if assocs[0].Account != "test_account" || assocs[0].User != "test_user" || assocs[0].Cluster != "artisan" || assocs[0].Partition != "compute" {
		t.Fatalf("Association fields do not match expected values: %+v", assocs[0])
	}

	defer client.DeleteAccount("test_account") // clean up after test

}

func TestDeleteAssociation_Integration(t *testing.T) {
	if !IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for association deletion because local SLURM config is not available")
	}

	apiUrl := os.Getenv("TEST_SLURM_API")
	user := os.Getenv("TEST_SLURM_USER")
	token := os.Getenv("TEST_SLURM_TOKEN")
	apiVersion := os.Getenv("TEST_SLURM_API_VERSION")

	client := New(apiUrl, user, token, apiVersion)

	CrearteAndValidateAccount(t, client)
	defer client.DeleteAccount("test_account") // clean up after test

	association := Association{
		Account:   "test_account",
		User:      "test_user",
		Cluster:   "artisan",
		Partition: "compute",
	}

	err := client.UpsertAssociation(association)
	if err != nil {
		t.Fatalf("Failed to create association: %v", err)
	}

	filter := AssocFilter{
		Account:   "test_account",
		User:      "test_user",
		Cluster:   "artisan",
		Partition: "compute",
	}
	err = client.DeleteAssociation(filter)
	if err != nil {
		t.Fatalf("Failed to delete association: %v", err)
	}

	assocs, err := client.ListAssociations(AssocFilter{
		Account:   "test_account",
		User:      "test_user",
		Cluster:   "artisan",
		Partition: "compute",
	})
	if err != nil {
		t.Fatalf("Failed to list associations after deletion: %v", err)
	}
	if len(assocs) != 0 {
		t.Fatalf("Expected no associations after deletion, but found: %+v", assocs)
	}
}

func TestDeleteAssociationWithPartitionSibling_Integration(t *testing.T) {
	if !IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for association deletion because local SLURM config is not available")
	}
	client := New(os.Getenv("TEST_SLURM_API"), os.Getenv("TEST_SLURM_USER"), os.Getenv("TEST_SLURM_TOKEN"), os.Getenv("TEST_SLURM_API_VERSION"))
	CrearteAndValidateAccount(t, client)
	defer client.DeleteAccount("test_account")

	for _, partition := range []string{"", "compute"} {
		if err := client.UpsertAssociation(Association{Account: "test_account", User: "test_user", Cluster: "artisan", Partition: partition}); err != nil {
			t.Fatalf("Failed to create association on partition %q: %v", partition, err)
		}
	}
	filter := AssocFilter{Account: "test_account", User: "test_user", Cluster: "artisan"}
	if err := client.DeleteAssociation(filter); err != nil {
		t.Fatalf("Failed to delete associations: %v", err)
	}
	if assocs, err := client.ListAssociations(filter); err != nil || len(assocs) != 0 {
		t.Fatalf("Expected no associations after deletion, got %+v (err %v)", assocs, err)
	}
}
