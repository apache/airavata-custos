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

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/pkg/models"
)

type pgComputeAllocationDiffStore struct {
	db *sqlx.DB
}

// NewComputeAllocationDiffStore returns a PostgreSQL-backed
// ComputeAllocationDiffStore.
func NewComputeAllocationDiffStore(db *sqlx.DB) ComputeAllocationDiffStore {
	return &pgComputeAllocationDiffStore{db: db}
}

// FindByAllocation lists each diff with the dates it left: 'epoch' plus the sum of its mapping's date deltas so far.
func (s *pgComputeAllocationDiffStore) FindByAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationResourceMappingDiff, error) {
	var diffs []models.ComputeAllocationResourceMappingDiff
	err := s.db.SelectContext(ctx, &diffs,
		`SELECT d.id, d.compute_allocation_resource_mapping_id, m.compute_cluster_resource_id, d.diff_type, d.su_amount_delta,
		        TIMESTAMPTZ 'epoch' + SUM(d.start_time_delta) OVER w AS start_time,
		        TIMESTAMPTZ 'epoch' + SUM(d.end_time_delta) OVER w AS end_time, d.created_at
		 FROM compute_allocation_resource_mapping_diffs d
		 JOIN compute_allocation_resource_mappings m ON m.id = d.compute_allocation_resource_mapping_id
		 WHERE m.compute_allocation_id = $1
		 WINDOW w AS (PARTITION BY d.compute_allocation_resource_mapping_id ORDER BY d.created_at, d.id)
		 ORDER BY d.created_at, d.id`, allocationID)
	if err != nil {
		return nil, err
	}
	return diffs, nil
}

// Create records d, storing its dates as microsecond deltas from the dates its mapping's earlier diffs sum to.
func (s *pgComputeAllocationDiffStore) Create(ctx context.Context, tx *sql.Tx, d *models.ComputeAllocationResourceMappingDiff) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO compute_allocation_resource_mapping_diffs
		     (id, compute_allocation_resource_mapping_id, diff_type, su_amount_delta, start_time_delta, end_time_delta, created_at)
		 SELECT $1, $2::varchar, $3, $4,
		        ROUND((EXTRACT(EPOCH FROM $5::timestamptz) - EXTRACT(EPOCH FROM COALESCE(SUM(start_time_delta), '0'))) * 1000000) * INTERVAL '1 microsecond',
		        ROUND((EXTRACT(EPOCH FROM $6::timestamptz) - EXTRACT(EPOCH FROM COALESCE(SUM(end_time_delta), '0'))) * 1000000) * INTERVAL '1 microsecond',
		        clock_timestamp()
		 FROM compute_allocation_resource_mapping_diffs
		 WHERE compute_allocation_resource_mapping_id = $2`,
		d.ID, d.ComputeAllocationResourceMappingID, d.DiffType, d.SUAmountDelta, d.StartTime, d.EndTime)
	return err
}
