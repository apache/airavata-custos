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

package applied

import (
	"context"
	"testing"

	"github.com/google/uuid"

	"github.com/apache/airavata-custos/internal/db/dbtest"
)

// Make sure a delivery takes a conflict over from the sweep, no one else does while it is pending or paused on it, and
// a finished delivery or a write releases it.
func TestRaiseConflictHasOneOwner(t *testing.T) {
	database := dbtest.Open(t, dbtest.CoreDSN(t), dbtest.Migrations{FS: migrationFS, Dir: "migrations", Name: "slurm_applied"})
	s, ctx, account, owner := &Store{db: database}, context.Background(), uuid.NewString(), uuid.NewString()
	database.MustExec(`INSERT INTO events (id, event_type, payload, source, trace_id, span_id) VALUES ($1, 't', '{}', 't', 't', 's')`, owner)
	database.MustExec(`INSERT INTO event_deliveries (id, event_id, subscriber, status, next_run_at) VALUES ($1, $1, 't', 'PENDING', now())`, owner)
	write := func(keepHeld bool) {
		if err := s.SetAssociation(ctx, "c", account, "u", map[string]string{"GrpTRES cpu": "4"}, keepHeld); err != nil {
			t.Fatalf("write: %v", err)
		}
	}
	raise := func(step, by string, want bool) {
		t.Helper()
		if got, err := s.RaiseConflict(ctx, "c", account, "u", by, nil); err != nil || got != want {
			t.Fatalf("%s: owner = %v, %v; want %v", step, got, err, want)
		}
	}
	write(false)
	raise("sweep first", Sweep, true)
	raise("sweep again", Sweep, false)
	raise("a delivery after the sweep", owner, true)
	raise("the owner again", owner, true)
	write(true)
	raise("another delivery", "other", false)
	database.MustExec(`UPDATE event_deliveries SET status = 'FAILED', conflict = '[]' WHERE id = $1`, owner)
	raise("another delivery while the owner is paused", "other", false)
	database.MustExec(`UPDATE event_deliveries SET conflict = NULL WHERE id = $1`, owner)
	write(true)
	raise("sweep once the finished owner is recorded over", Sweep, true)
	raise("another delivery", "other", true)
	write(false)
	raise("sweep after a write", Sweep, true)
}
