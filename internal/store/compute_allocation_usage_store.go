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
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/pkg/models"
)

const computeAllocationUsageColumns = "id, compute_allocation_id, used_raw_amount, used_su_amount, calculated_time, user_id, job_id, compute_cluster_resource_id"

// The end date counts as a whole day.
const inAllocationPeriod = `u.calculated_time >= a.start_time AND u.calculated_time < a.end_time + INTERVAL '1 day'`

type pgComputeAllocationUsageStore struct {
	db *sqlx.DB
}

// NewComputeAllocationUsageStore returns a PostgreSQL-backed
// ComputeAllocationUsageStore.
func NewComputeAllocationUsageStore(db *sqlx.DB) ComputeAllocationUsageStore {
	return &pgComputeAllocationUsageStore{db: db}
}

func (s *pgComputeAllocationUsageStore) FindByID(ctx context.Context, id string) (*models.ComputeAllocationUsage, error) {
	var u models.ComputeAllocationUsage
	err := s.db.GetContext(ctx, &u,
		`SELECT `+computeAllocationUsageColumns+` FROM compute_allocation_usages WHERE id = $1`, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &u, nil
}

func (s *pgComputeAllocationUsageStore) FindByAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationUsage, error) {
	var rows []models.ComputeAllocationUsage
	err := s.db.SelectContext(ctx, &rows,
		`SELECT u.id, u.compute_allocation_id, u.used_raw_amount, u.used_su_amount,
		        u.calculated_time, u.user_id, u.job_id, u.compute_cluster_resource_id
		 FROM compute_allocation_usages u
		 JOIN compute_allocations a ON a.id = u.compute_allocation_id
		 WHERE u.compute_allocation_id = $1 AND `+inAllocationPeriod+`
		 ORDER BY u.calculated_time`, allocationID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgComputeAllocationUsageStore) FindByUser(ctx context.Context, userID string) ([]models.ComputeAllocationUsage, error) {
	var rows []models.ComputeAllocationUsage
	err := s.db.SelectContext(ctx, &rows,
		`SELECT `+computeAllocationUsageColumns+`
		 FROM compute_allocation_usages
		 WHERE user_id = $1
		 ORDER BY calculated_time`, userID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgComputeAllocationUsageStore) FindByComputeAllocationIDAndJobID(ctx context.Context, allocationID, jobID string) (*models.ComputeAllocationUsage, error) {
	var u models.ComputeAllocationUsage
	err := s.db.GetContext(ctx, &u,
		`SELECT `+computeAllocationUsageColumns+` FROM compute_allocation_usages WHERE compute_allocation_id = $1 AND job_id = $2`, allocationID, jobID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &u, nil
}

func (s *pgComputeAllocationUsageStore) SumSUForAllocation(ctx context.Context, allocationID string) (float64, error) {
	var total float64
	err := s.db.GetContext(ctx, &total,
		`SELECT COALESCE(SUM(u.used_su_amount), 0)
		 FROM compute_allocation_usages u
		 JOIN compute_allocations a ON a.id = u.compute_allocation_id
		 WHERE u.compute_allocation_id = $1 AND `+inAllocationPeriod, allocationID)
	return total, err
}

func (s *pgComputeAllocationUsageStore) SumSUForUserInAllocation(ctx context.Context, allocationID, userID string) (float64, error) {
	var total float64
	err := s.db.GetContext(ctx, &total,
		`SELECT COALESCE(SUM(u.used_su_amount), 0)
		 FROM compute_allocation_usages u
		 JOIN compute_allocations a ON a.id = u.compute_allocation_id
		 WHERE u.compute_allocation_id = $1 AND u.user_id = $2 AND `+inAllocationPeriod, allocationID, userID)
	return total, err
}

func (s *pgComputeAllocationUsageStore) SumRawForSiblings(ctx context.Context, allocationID, resourceID, userID string) (float64, error) {
	var total float64
	err := s.db.GetContext(ctx, &total,
		`SELECT COALESCE(SUM(u.used_raw_amount), 0)
		 FROM compute_allocations a
		 JOIN compute_allocations o ON o.project_id = a.project_id AND o.compute_cluster_id = a.compute_cluster_id AND o.id <> a.id
		 JOIN compute_allocation_usages u ON u.compute_allocation_id = o.id
		 WHERE a.id = $1 AND ($2 = '' OR u.compute_cluster_resource_id = $2) AND ($3 = '' OR u.user_id = $3)`, allocationID, resourceID, userID)
	return total, err
}

func (s *pgComputeAllocationUsageStore) LatestCalculatedTimeForCluster(ctx context.Context, clusterID string) (*time.Time, error) {
	var latest sql.NullTime
	err := s.db.GetContext(ctx, &latest,
		`SELECT MAX(u.calculated_time)
		 FROM compute_allocation_usages u
		 JOIN compute_allocations a ON a.id = u.compute_allocation_id
		 WHERE a.compute_cluster_id = $1`, clusterID)
	if err != nil || !latest.Valid {
		return nil, err
	}
	return &latest.Time, nil
}

func (s *pgComputeAllocationUsageStore) Create(ctx context.Context, tx *sql.Tx, u *models.ComputeAllocationUsage) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO compute_allocation_usages
		     (id, compute_allocation_id, used_raw_amount, used_su_amount, calculated_time, user_id, job_id, compute_cluster_resource_id)
		 VALUES ($1, $2, $3, $4, $5, $6, $7, $8)`,
		u.ID, u.ComputeAllocationID, u.UsedRawAmount, u.UsedSUAmount, u.CalculatedTime, u.UserID, u.JobID, u.ComputeClusterResourceID)
	return err
}

func (s *pgComputeAllocationUsageStore) Delete(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM compute_allocation_usages WHERE id = $1`, id)
	return err
}

func (s *pgComputeAllocationUsageStore) DeleteByAllocationAndUser(ctx context.Context, tx *sql.Tx, allocationID, userID string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM compute_allocation_usages WHERE compute_allocation_id = $1 AND user_id = $2`, allocationID, userID)
	return err
}

func (s *pgComputeAllocationUsageStore) ReassignUser(ctx context.Context, tx *sql.Tx, fromUserID, toUserID string) error {
	_, err := tx.ExecContext(ctx, `UPDATE compute_allocation_usages SET user_id = $1 WHERE user_id = $2`, toUserID, fromUserID)
	return err
}

func (s *pgComputeAllocationUsageStore) SumByUserTx(ctx context.Context, tx *sql.Tx, userID string) (usages []UserAllocationUsage, err error) {
	err = (&sqlx.Tx{Tx: tx, Mapper: s.db.Mapper}).SelectContext(ctx, &usages, `SELECT compute_allocation_id, user_id, count(*) AS records,
		sum(used_su_amount) AS su FROM compute_allocation_usages WHERE user_id = $1 GROUP BY 1, 2 ORDER BY 1`, userID)
	return
}
