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
	"errors"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/pkg/models"
)

type pgComputeAllocationStore struct {
	db *sqlx.DB
}

// NewComputeAllocationStore returns a PostgreSQL-backed ComputeAllocationStore.
func NewComputeAllocationStore(db *sqlx.DB) ComputeAllocationStore {
	return &pgComputeAllocationStore{db: db}
}

const computeAllocationInsertColumns = `id, project_id, status, compute_cluster_id, su_amount, start_time, end_time, posix_group, group_provisioned_at`

// conflictsWithColumn names what keeps a waiting allocation from starting: an active allocation whose period
// overlaps its own, or the one before it when that was turned off before its end.
const conflictsWithColumn = `CASE WHEN compute_allocations.status = 'WAITING' THEN (SELECT o.id FROM compute_allocations o
	WHERE o.project_id = compute_allocations.project_id AND o.compute_cluster_id = compute_allocations.compute_cluster_id AND o.id <> compute_allocations.id
		AND (o.status = 'INACTIVE' AND o.start_time <= compute_allocations.start_time AND NOT EXISTS (SELECT 1 FROM compute_allocations n
				WHERE n.project_id = o.project_id AND n.compute_cluster_id = o.compute_cluster_id AND n.status IN ('ACTIVE', 'ENDED')
					AND n.start_time > o.start_time
					AND n.start_time <= compute_allocations.start_time)
			OR o.status = 'ACTIVE'
			AND o.start_time <= compute_allocations.end_time
			AND o.end_time >= compute_allocations.start_time)
	ORDER BY o.status, o.start_time DESC LIMIT 1) END AS conflicts_with`

// An allocation goes by its project's originated_id.
const computeAllocationColumns = computeAllocationInsertColumns + `, (SELECT p.originated_id FROM projects p WHERE p.id = project_id) AS name, ` + conflictsWithColumn

func (s *pgComputeAllocationStore) FindByID(ctx context.Context, id string) (*models.ComputeAllocation, error) {
	var a models.ComputeAllocation
	err := s.db.GetContext(ctx, &a,
		`SELECT `+computeAllocationColumns+` FROM compute_allocations WHERE id = $1`, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &a, nil
}

func (s *pgComputeAllocationStore) FindByIDTx(ctx context.Context, tx *sql.Tx, id string, lock RowLock) (*models.ComputeAllocation, error) {
	var r models.ComputeAllocation
	err := (&sqlx.Tx{Tx: tx, Mapper: s.db.Mapper}).GetContext(ctx, &r,
		`SELECT `+computeAllocationColumns+` FROM compute_allocations WHERE id = $1 `+string(lock), id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *pgComputeAllocationStore) FindByProject(ctx context.Context, projectID string) ([]models.ComputeAllocation, error) {
	var allocs []models.ComputeAllocation
	err := s.db.SelectContext(ctx, &allocs,
		`SELECT `+computeAllocationColumns+` FROM compute_allocations WHERE project_id = $1`, projectID)
	if err != nil {
		return nil, err
	}
	return allocs, nil
}

func (s *pgComputeAllocationStore) FindByCluster(ctx context.Context, clusterID string) ([]models.ComputeAllocation, error) {
	var allocs []models.ComputeAllocation
	err := s.db.SelectContext(ctx, &allocs,
		`SELECT `+computeAllocationColumns+` FROM compute_allocations WHERE compute_cluster_id = $1 ORDER BY start_time, status, id`, clusterID)
	if err != nil {
		return nil, err
	}
	return allocs, nil
}

func (s *pgComputeAllocationStore) FindByClusterTx(ctx context.Context, tx *sql.Tx, clusterID string) ([]models.ComputeAllocation, error) {
	var allocs []models.ComputeAllocation
	err := (&sqlx.Tx{Tx: tx, Mapper: s.db.Mapper}).SelectContext(ctx, &allocs,
		`SELECT `+computeAllocationColumns+` FROM compute_allocations WHERE compute_cluster_id = $1`, clusterID)
	if err != nil {
		return nil, err
	}
	return allocs, nil
}

func (s *pgComputeAllocationStore) LockByProjectAndCluster(ctx context.Context, tx *sql.Tx, projectID, clusterID string) ([]models.ComputeAllocation, error) {
	const scope = ` FROM compute_allocations WHERE project_id = $1 AND compute_cluster_id = $2 ORDER BY start_time, id`
	// Read after locking: a read that waits for its locks sees each row's siblings as they were before.
	if _, err := tx.ExecContext(ctx, `SELECT 1`+scope+` FOR UPDATE`, projectID, clusterID); err != nil {
		return nil, err
	}
	var allocs []models.ComputeAllocation
	err := (&sqlx.Tx{Tx: tx, Mapper: s.db.Mapper}).SelectContext(ctx, &allocs, `SELECT `+computeAllocationColumns+scope, projectID, clusterID)
	return allocs, err
}

func (s *pgComputeAllocationStore) FindDue(ctx context.Context, day time.Time) ([]models.ComputeAllocation, error) {
	var allocs []models.ComputeAllocation
	err := s.db.SelectContext(ctx, &allocs, `SELECT DISTINCT project_id, compute_cluster_id FROM compute_allocations
		WHERE status IN ('ACTIVE', 'WAITING') AND end_time < $1
			OR status = 'WAITING' AND start_time <= $1`, day)
	return allocs, err
}

func (s *pgComputeAllocationStore) Create(ctx context.Context, tx *sql.Tx, a *models.ComputeAllocation) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO compute_allocations (`+computeAllocationInsertColumns+`)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)`,
		a.ID, a.ProjectID, string(a.Status), a.ComputeClusterID, a.SUAmount, a.StartTime, a.EndTime, a.PosixGroup, a.GroupProvisionedAt)
	return err
}

func (s *pgComputeAllocationStore) Update(ctx context.Context, tx *sql.Tx, a *models.ComputeAllocation) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE compute_allocations
		 SET project_id = $1, status = $2, compute_cluster_id = $3,
		     su_amount = $4, start_time = $5, end_time = $6
		 WHERE id = $7`,
		a.ProjectID, string(a.Status), a.ComputeClusterID,
		a.SUAmount, a.StartTime, a.EndTime, a.ID)
	return err
}

func (s *pgComputeAllocationStore) Delete(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM compute_allocations WHERE id = $1`, id)
	return err
}

func (s *pgComputeAllocationStore) MarkGroupProvisioned(ctx context.Context, tx *sql.Tx, id string, at time.Time) (bool, error) {
	return execOnce(ctx, tx, `UPDATE compute_allocations SET group_provisioned_at = $1 WHERE id = $2 AND group_provisioned_at IS NULL`, at, id)
}

// FindByParticipant returns the allocations where the user holds an active
// membership, or a governance role on the parent project. Ordered like List
// (start_time descending).
func (s *pgComputeAllocationStore) FindByParticipant(ctx context.Context, userID string) ([]models.ComputeAllocation, error) {
	var rows []models.ComputeAllocation
	err := s.db.SelectContext(ctx, &rows,
		`SELECT `+computeAllocationColumns+` FROM compute_allocations
		  WHERE EXISTS (SELECT 1 FROM project_roles r
		                 WHERE r.user_id = $1 AND r.project_id = compute_allocations.project_id
		                   AND (r.compute_allocation_id IS NULL OR r.compute_allocation_id = compute_allocations.id))
		  ORDER BY start_time DESC`, userID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

// RoleForUser returns the user's role on the allocation, a project-wide role
// before MEMBER, or "" for none.
func (s *pgComputeAllocationStore) RoleForUser(ctx context.Context, allocationID, userID string) (models.ProjectRole, error) {
	var role models.ProjectRole
	err := s.db.GetContext(ctx, &role,
		`SELECT r.role FROM compute_allocations a
		   JOIN project_roles r ON r.project_id = a.project_id AND r.user_id = $2
		                       AND (r.compute_allocation_id IS NULL OR r.compute_allocation_id = a.id)
		  WHERE a.id = $1
		  ORDER BY r.compute_allocation_id NULLS FIRST LIMIT 1`, allocationID, userID)
	if errors.Is(err, sql.ErrNoRows) {
		return "", nil
	}
	return role, err
}

func (s *pgComputeAllocationStore) List(ctx context.Context, f AllocationListFilter) ([]models.ComputeAllocation, int, error) {
	where := []string{}
	args := []any{}
	if f.ProjectID != "" {
		where = append(where, `project_id = ?`)
		args = append(args, f.ProjectID)
	}
	if f.Status != "" {
		where = append(where, `status = ?`)
		args = append(args, f.Status)
	}
	if f.Query != "" {
		where = append(where, `project_id IN (SELECT id FROM projects WHERE originated_id ILIKE ?)`)
		args = append(args, "%"+f.Query+"%")
	}
	clause := ""
	if len(where) > 0 {
		clause = " WHERE " + strings.Join(where, " AND ")
	}
	var total int
	if err := s.db.GetContext(ctx, &total, s.db.Rebind(`SELECT COUNT(*) FROM compute_allocations`+clause), args...); err != nil {
		return nil, 0, err
	}
	query := `SELECT ` + computeAllocationColumns + ` FROM compute_allocations` + clause +
		` ORDER BY start_time DESC LIMIT ? OFFSET ?`
	args = append(args, f.Limit, f.Offset)
	var rows []models.ComputeAllocation
	if err := s.db.SelectContext(ctx, &rows, s.db.Rebind(query), args...); err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}
