//go:build integration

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

package limits

import (
	"context"
	"database/sql"
	"errors"
	"slices"
	"testing"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	slurmdb "github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/db"
	"github.com/apache/airavata-custos/internal/db"
	"github.com/apache/airavata-custos/internal/db/dbtest"
)

// seed inserts an allocation with one membership, and returns their ids.
func seed(t *testing.T) (database *sqlx.DB, allocationID, membershipID string) {
	t.Helper()
	database = dbtest.Open(t, dbtest.CoreDSN(t), dbtest.Migrations{FS: slurmdb.MigrationFS(), Dir: "migrations", Name: "slurm"})
	id := uuid.NewString()
	allocationID, membershipID = "a-"+id, "m-"+id
	for _, stmt := range []string{
		`INSERT INTO organizations (id, originated_id, name) VALUES ('o-'||$1, 'o-'||$1, 'Org')`,
		`INSERT INTO users (id, organization_id, first_name, last_name, middle_name, email, status) VALUES ('u-'||$1, 'o-'||$1, 'A', 'B', '', $1||'@example.org', 'ACTIVE')`,
		`INSERT INTO compute_clusters (id, name) VALUES ('c-'||$1, 'c-'||$1)`,
		`INSERT INTO projects (id, originated_id, title, origination, project_pi_id, status, created_time) VALUES ('p-'||$1, 'p-'||$1, 'P', 'TEST', 'u-'||$1, 'ACTIVE', NOW())`,
		`INSERT INTO compute_allocations (id, project_id, name, status, compute_cluster_id) VALUES ('a-'||$1, 'p-'||$1, 'a-'||$1, 'ACTIVE', 'c-'||$1)`,
		`INSERT INTO compute_allocation_memberships (id, compute_allocation_id, user_id, start_time, end_time, membership_status) VALUES ('m-'||$1, 'a-'||$1, 'u-'||$1, NOW(), NOW(), 'ACTIVE')`,
	} {
		if _, err := database.Exec(stmt, id); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	return database, allocationID, membershipID
}

func TestLimitsReplaceOneScopeOnly(t *testing.T) {
	database, allocationID, membershipID := seed(t)
	s, ctx := &store{db: database}, context.Background()
	if err := db.TxFn(ctx, database, func(tx *sql.Tx) error {
		return errors.Join(
			s.replaceLimits(ctx, tx, AllocationScope, allocationID, []ResourceLimit{{TRES: "cpu", GrpTRES: new(int64(8))}, {TRES: "gres/gpu", GrpTRES: new(int64(2))}}),
			s.replaceLimits(ctx, tx, MembershipScope, membershipID, []ResourceLimit{{TRES: "cpu", GrpTRES: new(int64(4))}}),
			s.replaceLimits(ctx, tx, AllocationScope, allocationID, []ResourceLimit{{TRES: "mem", GrpTRES: new(int64(1024))}}),
		)
	}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	if got, err := s.limits(ctx, AllocationScope, allocationID); err != nil || len(got) != 1 || got[0].TRES != "mem" || *got[0].GrpTRES != 1024 {
		t.Fatalf("allocation limits = %+v, %v; want only mem=1024", got, err)
	}
	if got, err := s.limits(ctx, MembershipScope, membershipID); err != nil || len(got) != 1 || *got[0].GrpTRES != 4 {
		t.Fatalf("member limits = %+v, %v; want cpu=4", got, err)
	}
}

func TestCatalogReplaceDropsWhatSLURMNoLongerLists(t *testing.T) {
	database, allocationID, _ := seed(t)
	s, ctx, clusterID := &store{db: database}, context.Background(), "c-"+allocationID[2:]
	replace := func(qos []QoS, partitions []Partition) {
		if err := db.TxFn(ctx, database, func(tx *sql.Tx) error {
			return errors.Join(s.replaceQoS(ctx, tx, clusterID, qos), s.replacePartitions(ctx, tx, clusterID, partitions))
		}); err != nil {
			t.Fatalf("replace: %v", err)
		}
	}
	replace([]QoS{{Name: "gpu"}, {Name: "long", MaxWallPerJob: new(int64(2880))}}, []Partition{{Name: "cpu"}, {Name: "gpu", QoS: "gpu"}})
	replace([]QoS{{Name: "long", Flags: []string{"DENY_LIMIT"}}}, []Partition{{Name: "gpu", QoS: "long", State: []string{"UP"}, TotalNodes: 2, TotalCPUs: 8}})
	if got, err := s.qos(ctx, clusterID); err != nil || len(got) != 1 || got[0].Name != "long" || got[0].MaxWallPerJob != nil || !slices.Equal(got[0].Flags, []string{"DENY_LIMIT"}) {
		t.Fatalf("qos = %+v, %v; want only long, as last listed", got, err)
	}
	if got, err := s.partitions(ctx, clusterID); err != nil || len(got) != 1 || got[0].Name != "gpu" || got[0].QoS != "long" || !slices.Equal(got[0].State, []string{"UP"}) || got[0].TotalCPUs != 8 {
		t.Fatalf("partitions = %+v, %v; want only gpu, as last listed", got, err)
	}
}

func TestQoSGrantNamesOnlyTheClustersQoS(t *testing.T) {
	database, allocationID, _ := seed(t)
	s, ctx := &store{db: database}, context.Background()
	if _, err := database.Exec(`INSERT INTO compute_clusters (id, name) VALUES ('other-'||$1, 'other-'||$1)`, allocationID); err != nil {
		t.Fatal(err)
	}
	if err := db.TxFn(ctx, database, func(tx *sql.Tx) error {
		return errors.Join(
			s.replaceQoS(ctx, tx, "c-"+allocationID[2:], []QoS{{Name: "gpu"}, {Name: "long"}}),
			s.replaceQoS(ctx, tx, "other-"+allocationID, []QoS{{Name: "debug"}}),
		)
	}); err != nil {
		t.Fatalf("replace: %v", err)
	}
	for _, c := range []struct {
		qos, unknown []string
	}{
		{[]string{}, nil},
		{[]string{"long", "gpu"}, nil},
		{[]string{"gpu", "debug", "missing"}, []string{"debug", "missing"}},
	} {
		var got []string
		if err := db.TxFn(ctx, database, func(tx *sql.Tx) (err error) {
			got, err = s.unknownQoS(ctx, tx, allocationID, c.qos)
			return err
		}); err != nil || !slices.Equal(got, c.unknown) {
			t.Errorf("unknownQoS(%v) = %v, %v; want %v", c.qos, got, err, c.unknown)
		}
	}
}
