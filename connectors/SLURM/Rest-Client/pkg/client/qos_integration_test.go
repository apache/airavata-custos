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
	"slices"
	"testing"
)

func TestQoSRoundTrip_Integration(t *testing.T) {
	if !IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for QoS because local SLURM config is not available")
	}
	c := New(os.Getenv("TEST_SLURM_API"), os.Getenv("TEST_SLURM_USER"), os.Getenv("TEST_SLURM_TOKEN"), os.Getenv("TEST_SLURM_API_VERSION"))
	const name = "custos-test-qos"
	c.DeleteQoS(name)
	defer c.DeleteQoS(name)

	wall := int64(90)
	want := QoS{
		Name: name, Description: "test", Priority: 7, MaxWallPerJob: &wall,
		GrpTRES:        []TRES{{Type: "cpu", Count: 16}, {Type: "mem", Count: 4096}},
		GrpTRESMins:    []TRES{{Type: "cpu", Count: 600}},
		MaxTRESPerUser: []TRES{{Type: "cpu", Count: 4}},
	}
	if err := c.UpsertQoS(want); err != nil {
		t.Fatalf("upsert: %v", err)
	}
	got, err := c.GetQoS(name)
	if err != nil || got == nil {
		t.Fatalf("get: %v %v", got, err)
	}
	if got.Priority != 7 || got.MaxWallPerJob == nil || *got.MaxWallPerJob != 90 || got.MaxJobsPerUser != nil ||
		len(got.GrpTRES) != 2 || len(got.GrpTRESMins) != 1 || len(got.MaxTRESPerUser) != 1 {
		t.Fatalf("got %+v", *got)
	}

	// SLURM accepts a QoS list that does not hold its default when the first is sent as the default.
	CrearteAndValidateAccount(t, c)
	defer c.DeleteAccount("test_account")
	assoc := Association{Account: "test_account", User: "test_user", Cluster: "artisan", QoS: []string{name, "normal"}}
	if err := c.UpsertAssociation(assoc); err != nil {
		t.Fatalf("upsert association: %v", err)
	}
	if assocs, err := c.ListAssociations(AssocFilter{Account: "test_account", User: "test_user", Cluster: "artisan"}); err != nil || len(assocs) != 1 || len(assocs[0].QoS) != 2 {
		t.Fatalf("association qos: %+v %v", assocs, err)
	}

	// A nil limit and a -1 count clear what the first write set.
	if err := c.UpsertQoS(QoS{Name: name, GrpTRES: []TRES{{Type: "mem", Count: -1}}}); err != nil {
		t.Fatalf("clear: %v", err)
	}
	got, err = c.GetQoS(name)
	if err != nil || got == nil {
		t.Fatalf("get after clear: %v %v", got, err)
	}
	if got.MaxWallPerJob != nil || len(got.GrpTRES) != 1 || got.GrpTRES[0].Type != "cpu" {
		t.Fatalf("after clear got %+v", *got)
	}

	if err := c.DeleteQoS(name); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if got, err := c.GetQoS(name); err != nil || got != nil {
		t.Fatalf("after delete got %v %v", got, err)
	}
}

func TestListTRES_Integration(t *testing.T) {
	if !IsLocalSlurmConfigAvailable() {
		t.Skip("Skipping integration test for TRES because local SLURM config is not available")
	}
	c := New(os.Getenv("TEST_SLURM_API"), os.Getenv("TEST_SLURM_USER"), os.Getenv("TEST_SLURM_TOKEN"), os.Getenv("TEST_SLURM_API_VERSION"))
	tres, err := c.ListTRES()
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !slices.ContainsFunc(tres, func(tres TRES) bool { return tres.Type == "cpu" }) {
		t.Fatalf("expected cpu among %+v", tres)
	}
}
