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
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jmoiron/sqlx"
)

type store struct{ db *sqlx.DB }

func (s *store) limits(ctx context.Context, sc Scope, id string) ([]ResourceLimit, error) {
	rows := []ResourceLimit{}
	err := s.db.SelectContext(ctx, &rows, `SELECT tres, grp_tres FROM slurm_limits WHERE `+string(sc)+` = $1 ORDER BY tres`, id)
	return rows, err
}

func (s *store) replaceLimits(ctx context.Context, tx *sql.Tx, sc Scope, id string, limits []ResourceLimit) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM slurm_limits WHERE `+string(sc)+` = $1`, id); err != nil {
		return err
	}
	for _, l := range limits {
		if _, err := tx.ExecContext(ctx, `INSERT INTO slurm_limits (`+string(sc)+`, tres, grp_tres) VALUES ($1, $2, $3)`, id, l.TRES, l.GrpTRES); err != nil {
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

func (s *store) replaceGrant(ctx context.Context, tx *sql.Tx, allocationID string, qos []string) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM slurm_qos_grants WHERE compute_allocation_id = $1`, allocationID); err != nil || len(qos) == 0 {
		return err
	}
	_, err := tx.ExecContext(ctx, `INSERT INTO slurm_qos_grants (compute_allocation_id, qos) VALUES ($1, $2)`, allocationID, qos)
	return err
}

// unknownQoS returns the names in qos that SLURM does not define on the allocation's cluster.
func (s *store) unknownQoS(ctx context.Context, tx *sql.Tx, allocationID string, qos []string) ([]string, error) {
	rows, err := tx.QueryContext(ctx, `SELECT name FROM unnest($2::text[]) AS name
		WHERE name NOT IN (SELECT q.name FROM slurm_qos q JOIN compute_allocations a ON a.compute_cluster_id = q.compute_cluster_id WHERE a.id = $1)`, allocationID, qos)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var unknown []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		unknown = append(unknown, name)
	}
	return unknown, rows.Err()
}

func (s *store) qos(ctx context.Context, clusterID string) ([]QoS, error) {
	rows := []QoS{}
	err := s.db.SelectContext(ctx, &rows, `SELECT name, description, flags, max_wall_per_job, refreshed_at FROM slurm_qos WHERE compute_cluster_id = $1 ORDER BY name`, clusterID)
	return rows, err
}

func (s *store) partitions(ctx context.Context, clusterID string) ([]Partition, error) {
	rows := []Partition{}
	err := s.db.SelectContext(ctx, &rows, `SELECT name, qos, state, total_nodes, total_cpus, refreshed_at FROM slurm_partitions WHERE compute_cluster_id = $1 ORDER BY name`, clusterID)
	return rows, err
}

func (s *store) replaceQoS(ctx context.Context, tx *sql.Tx, clusterID string, qos []QoS) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM slurm_qos WHERE compute_cluster_id = $1`, clusterID); err != nil {
		return err
	}
	for _, q := range qos {
		if _, err := tx.ExecContext(ctx, `INSERT INTO slurm_qos (compute_cluster_id, name, description, flags, max_wall_per_job) VALUES ($1, $2, $3, COALESCE($4::text[], '{}'), $5)`,
			clusterID, q.Name, q.Description, q.Flags, q.MaxWallPerJob); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) replacePartitions(ctx context.Context, tx *sql.Tx, clusterID string, partitions []Partition) error {
	if _, err := tx.ExecContext(ctx, `DELETE FROM slurm_partitions WHERE compute_cluster_id = $1`, clusterID); err != nil {
		return err
	}
	for _, p := range partitions {
		if _, err := tx.ExecContext(ctx, `INSERT INTO slurm_partitions (compute_cluster_id, name, qos, state, total_nodes, total_cpus) VALUES ($1, $2, $3, COALESCE($4::text[], '{}'), $5, $6)`,
			clusterID, p.Name, p.QoS, p.State, p.TotalNodes, p.TotalCPUs); err != nil {
			return err
		}
	}
	return nil
}

func (s *store) appliedAssociation(ctx context.Context, cluster, account, user string) (map[string]string, error) {
	var state []byte
	err := s.db.GetContext(ctx, &state, `SELECT state FROM slurm_applied_associations WHERE cluster = $1 AND account = $2 AND "user" = $3`, cluster, account, user)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	applied := map[string]string{}
	return applied, cmp.Or(err, json.Unmarshal(state, &applied))
}

func (s *store) replaceAppliedAssociation(ctx context.Context, cluster, account, user string, state map[string]string) error {
	body, _ := json.Marshal(state)
	_, err := s.db.ExecContext(ctx, `INSERT INTO slurm_applied_associations (cluster, account, "user", state) VALUES ($1, $2, $3, $4)
		 ON CONFLICT (cluster, account, "user") DO UPDATE SET state = EXCLUDED.state`, cluster, account, user, string(body))
	return err
}
