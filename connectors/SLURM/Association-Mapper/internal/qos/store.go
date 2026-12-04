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

package qos

import (
	"context"
	"database/sql"
	"errors"

	"github.com/jmoiron/sqlx"
)

// An allocation uses a QoS when it or one of its members grants it.
const qosSelect = `SELECT q.id, q.compute_cluster_id, q.name, q.description, q.priority,
	       q.max_wall_minutes_per_job, q.max_jobs_per_user, q.resource_limits,
	       (SELECT COUNT(*) FROM compute_allocations a
	         WHERE a.compute_cluster_id = q.compute_cluster_id
	           AND (EXISTS (SELECT 1 FROM slurm_allocation_qos g
	                         WHERE g.compute_allocation_id = a.id AND q.name = ANY(g.qos))
	             OR EXISTS (SELECT 1 FROM slurm_membership_qos g
	                          JOIN compute_allocation_memberships m ON m.id = g.compute_allocation_membership_id
	                         WHERE m.compute_allocation_id = a.id AND q.name = ANY(g.qos)))) AS allocation_count
	  FROM slurm_qos q`

type store struct {
	db *sqlx.DB
}

func (s *store) findByID(ctx context.Context, id string) (*QoS, error) {
	var q QoS
	err := s.db.GetContext(ctx, &q, qosSelect+` WHERE q.id = $1`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &q, nil
}

func (s *store) findByCluster(ctx context.Context, clusterID string) ([]QoS, error) {
	rows := []QoS{}
	err := s.db.SelectContext(ctx, &rows, qosSelect+` WHERE q.compute_cluster_id = $1 ORDER BY q.name`, clusterID)
	return rows, err
}

func (s *store) create(ctx context.Context, tx *sql.Tx, q *QoS) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO slurm_qos (id, compute_cluster_id, name, description, priority, max_wall_minutes_per_job, max_jobs_per_user, resource_limits)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		q.ID, q.ComputeClusterID, q.Name, q.Description, q.Priority, q.MaxWallMinutesPerJob, q.MaxJobsPerUser, q.ResourceLimits)
	return err
}

func (s *store) update(ctx context.Context, tx *sql.Tx, q *QoS) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE slurm_qos
		 SET description = $1, priority = $2, max_wall_minutes_per_job = $3, max_jobs_per_user = $4, resource_limits = $5
		 WHERE id = $6`,
		q.Description, q.Priority, q.MaxWallMinutesPerJob, q.MaxJobsPerUser, q.ResourceLimits, q.ID)
	return err
}

func (s *store) delete(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM slurm_qos WHERE id = $1`, id)
	return err
}

func (s *store) allocationQoS(ctx context.Context, allocationID string) ([]string, error) {
	qos := []string{}
	err := s.db.QueryRowContext(ctx, `SELECT qos FROM slurm_allocation_qos WHERE compute_allocation_id = $1`, allocationID).Scan(&qos)
	if errors.Is(err, sql.ErrNoRows) {
		return qos, nil
	}
	return qos, err
}

func (s *store) setAllocationQoS(ctx context.Context, tx *sql.Tx, allocationID string, qos []string) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO slurm_allocation_qos (compute_allocation_id, qos) VALUES ($1, $2)
		 ON CONFLICT (compute_allocation_id) DO UPDATE SET qos = EXCLUDED.qos`, allocationID, qos)
	return err
}

func (s *store) membershipQoS(ctx context.Context, membershipID string) ([]string, error) {
	var qos []string
	err := s.db.QueryRowContext(ctx, `SELECT qos FROM slurm_membership_qos WHERE compute_allocation_membership_id = $1`, membershipID).Scan(&qos)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	return qos, err
}

// memberQoSByAllocation returns the own QoS names of the allocation's members, by membership ID.
func (s *store) memberQoSByAllocation(ctx context.Context, allocationID string) (map[string][]string, error) {
	rows, err := s.db.QueryContext(ctx,
		`SELECT g.compute_allocation_membership_id, g.qos
		   FROM slurm_membership_qos g
		   JOIN compute_allocation_memberships m ON m.id = g.compute_allocation_membership_id
		  WHERE m.compute_allocation_id = $1`, allocationID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	members := map[string][]string{}
	for rows.Next() {
		var id string
		var qos []string
		if err := rows.Scan(&id, &qos); err != nil {
			return nil, err
		}
		members[id] = qos
	}
	return members, rows.Err()
}

// setMembershipQoS replaces the member's own QoS names; nil removes them, so the member inherits.
func (s *store) setMembershipQoS(ctx context.Context, tx *sql.Tx, membershipID string, qos []string) error {
	if qos == nil {
		_, err := tx.ExecContext(ctx, `DELETE FROM slurm_membership_qos WHERE compute_allocation_membership_id = $1`, membershipID)
		return err
	}
	_, err := tx.ExecContext(ctx,
		`INSERT INTO slurm_membership_qos (compute_allocation_membership_id, qos) VALUES ($1, $2)
		 ON CONFLICT (compute_allocation_membership_id) DO UPDATE SET qos = EXCLUDED.qos`, membershipID, qos)
	return err
}
