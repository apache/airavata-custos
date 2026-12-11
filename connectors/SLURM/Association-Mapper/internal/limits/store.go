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

	"github.com/jmoiron/sqlx"
)

type store struct {
	db *sqlx.DB
}

func (s *store) limits(ctx context.Context, sc Scope, id string) ([]ResourceLimit, error) {
	rows := []ResourceLimit{}
	err := s.db.SelectContext(ctx, &rows,
		`SELECT tres, grp_tres FROM slurm_limits WHERE `+string(sc)+` = $1 ORDER BY tres`, id)
	return rows, err
}

func (s *store) replaceLimits(ctx context.Context, tx *sql.Tx, sc Scope, id string, limits []ResourceLimit) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM slurm_limits WHERE `+string(sc)+` = $1`, id); err != nil {
		return err
	}
	for _, l := range limits {
		if _, err := tx.ExecContext(ctx,
			`INSERT INTO slurm_limits (`+string(sc)+`, tres, grp_tres) VALUES ($1, $2, $3)`,
			id, l.TRES, l.GrpTRES); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) grant(ctx context.Context, allocationID string) ([]string, error) {
	var qos []string
	err := s.db.QueryRowContext(ctx, `SELECT qos FROM slurm_qos_grants WHERE compute_allocation_id = $1`, allocationID).Scan(&qos)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return qos, err
}

// replaceGrant replaces the allocation's granted QoS names; an empty list removes the grant.
func (s *store) replaceGrant(ctx context.Context, tx *sql.Tx, allocationID string, qos []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM slurm_qos_grants WHERE compute_allocation_id = $1`, allocationID); err != nil || len(qos) == 0 {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO slurm_qos_grants (compute_allocation_id, qos) VALUES ($1, $2)`, allocationID, qos)
	return err
}
