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

package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
)

type pgConnectorAppliedStateStore struct {
	db *sqlx.DB
}

// NewConnectorAppliedStateStore returns a PostgreSQL-backed ConnectorAppliedStateStore.
func NewConnectorAppliedStateStore(db *sqlx.DB) ConnectorAppliedStateStore {
	return &pgConnectorAppliedStateStore{db: db}
}

func (s *pgConnectorAppliedStateStore) Find(ctx context.Context, subscriber, target string) (map[string]string, error) {
	var raw []byte
	err := s.db.GetContext(ctx, &raw,
		`SELECT state FROM connector_applied_states WHERE subscriber = $1 AND target = $2`, subscriber, target)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	state := map[string]string{}
	return state, json.Unmarshal(raw, &state)
}

func (s *pgConnectorAppliedStateStore) Save(ctx context.Context, subscriber, target string, state map[string]string) error {
	body, err := json.Marshal(state)
	if err != nil {
		return err
	}
	_, err = s.db.ExecContext(ctx,
		`INSERT INTO connector_applied_states (subscriber, target, state)
		 VALUES ($1, $2, $3::jsonb)
		 ON CONFLICT (subscriber, target) DO UPDATE SET state = EXCLUDED.state`,
		subscriber, target, string(body))
	return err
}
