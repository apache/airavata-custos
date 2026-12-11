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
		`INSERT INTO compute_allocations (id, project_id, name, status, compute_cluster_id, initial_su_amount, start_time, end_time) VALUES ('a-'||$1, 'p-'||$1, 'a-'||$1, 'ACTIVE', 'c-'||$1, 0, NOW(), NOW())`,
		`INSERT INTO compute_allocation_memberships (id, compute_allocation_id, user_id, start_time, end_time, membership_status) VALUES ('m-'||$1, 'a-'||$1, 'u-'||$1, NOW(), NOW(), 'ACTIVE')`,
	} {
		if _, err := database.Exec(stmt, id); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	return database, allocationID, membershipID
}

func inTx(t *testing.T, database *sqlx.DB, fn func(tx *sql.Tx) error) {
	t.Helper()
	if err := db.TxFn(context.Background(), database, fn); err != nil {
		t.Fatalf("tx: %v", err)
	}
}

func ptr(n int64) *int64 { return &n }

func TestLimitsReplaceOneScopeOnly(t *testing.T) {
	database, allocationID, membershipID := seed(t)
	s, ctx := &store{db: database}, context.Background()
	inTx(t, database, func(tx *sql.Tx) error {
		return s.replaceLimits(ctx, tx, AllocationScope, allocationID, []ResourceLimit{{TRES: "cpu", GrpTRES: ptr(8)}, {TRES: "gres/gpu", GrpTRES: ptr(2)}})
	})
	inTx(t, database, func(tx *sql.Tx) error {
		return s.replaceLimits(ctx, tx, MembershipScope, membershipID, []ResourceLimit{{TRES: "cpu", GrpTRES: ptr(4)}})
	})
	inTx(t, database, func(tx *sql.Tx) error {
		return s.replaceLimits(ctx, tx, AllocationScope, allocationID, []ResourceLimit{{TRES: "mem", GrpTRES: ptr(1024)}})
	})
	if got, err := s.limits(ctx, AllocationScope, allocationID); err != nil || len(got) != 1 || got[0].TRES != "mem" || *got[0].GrpTRES != 1024 {
		t.Fatalf("allocation limits = %+v, %v; want only mem=1024", got, err)
	}
	if got, err := s.limits(ctx, MembershipScope, membershipID); err != nil || len(got) != 1 || *got[0].GrpTRES != 4 {
		t.Fatalf("member limits = %+v, %v; want cpu=4", got, err)
	}
}
