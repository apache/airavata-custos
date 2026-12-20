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

// Package applied keeps what Custos last wrote to each member's SLURM association, so a later write can tell changes made in SLURM.
package applied

import (
	"cmp"
	"context"
	"database/sql"
	"embed"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/internal/db"
)

//go:embed migrations/*.sql
var migrationFS embed.FS

type Store struct{ db *sqlx.DB }

// Open creates the store's table if missing and returns the store.
func Open(database *sqlx.DB) (*Store, error) {
	if err := db.MigrateConnectorFS(database, migrationFS, "migrations", "slurm_applied"); err != nil {
		return nil, err
	}
	return &Store{db: database}, nil
}

// Association returns what Custos last wrote to an association by property, nil if it never wrote one.
func (s *Store) Association(ctx context.Context, cluster, account, user string) (map[string]string, error) {
	var state []byte
	err := s.db.GetContext(ctx, &state, `SELECT state FROM slurm_applied_associations WHERE cluster = $1 AND account = $2 AND "user" = $3`, cluster, account, user)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	applied := map[string]string{}
	return applied, cmp.Or(err, json.Unmarshal(state, &applied))
}

// SetAssociation records state as what Custos last wrote to an association, which ends its raised conflict.
// keepHeld leaves a conflict an unfinished delivery holds as it is, for a sweep that only found SLURM holding state.
func (s *Store) SetAssociation(ctx context.Context, cluster, account, user string, state map[string]string, keepHeld bool) error {
	body, _ := json.Marshal(state)
	_, err := s.db.ExecContext(ctx, `INSERT INTO slurm_applied_associations (cluster, account, "user", state) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (cluster, account, "user") DO UPDATE SET state = EXCLUDED.state, raised_by = ''
			WHERE (slurm_applied_associations.state, slurm_applied_associations.raised_by) IS DISTINCT FROM (EXCLUDED.state, '')
				AND (NOT $5 OR NOT EXISTS (SELECT 1 FROM event_deliveries d WHERE d.id = slurm_applied_associations.raised_by
					AND (d.status = 'PENDING' OR d.conflict IS NOT NULL)))`, cluster, account, user, string(body), keepHeld)
	return err
}

// Sweep raises a conflict outside any delivery.
const Sweep = "sweep"

// RaiseConflict claims an association's conflict for by and runs publish, if set, in the same transaction, reporting
// whether by owns it. The sweep claims only an unraised conflict; a delivery also takes one from the sweep or itself.
// Either takes one whose delivery has finished without it, as after a handover.
func (s *Store) RaiseConflict(ctx context.Context, cluster, account, user, by string, publish func(*sql.Tx) error) (owner bool, err error) {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return false, err
	}
	defer tx.Rollback()
	result, err := tx.ExecContext(ctx, `UPDATE slurm_applied_associations SET raised_by = $4
		 WHERE cluster = $1 AND account = $2 AND "user" = $3 AND (raised_by = '' OR ($4 <> $5 AND raised_by IN ($5, $4))
			OR EXISTS (SELECT 1 FROM event_deliveries d WHERE d.id = raised_by AND d.status <> 'PENDING' AND d.conflict IS NULL))`,
		cluster, account, user, by, Sweep)
	if err != nil {
		return false, err
	}
	if n, err := result.RowsAffected(); err != nil || n == 0 {
		return false, err
	}
	if publish != nil {
		if err := publish(tx); err != nil {
			return false, err
		}
	}
	return true, tx.Commit()
}
