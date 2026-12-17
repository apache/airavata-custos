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

const computeAllocationResourceMappingColumns = "id, compute_allocation_id, compute_cluster_resource_id, su_amount, start_time, end_time"

type pgComputeAllocationResourceMappingStore struct {
	db *sqlx.DB
}

// NewComputeAllocationResourceMappingStore returns a PostgreSQL-backed
// ComputeAllocationResourceMappingStore.
func NewComputeAllocationResourceMappingStore(db *sqlx.DB) ComputeAllocationResourceMappingStore {
	return &pgComputeAllocationResourceMappingStore{db: db}
}

func (s *pgComputeAllocationResourceMappingStore) FindByPairTx(ctx context.Context, tx *sql.Tx, allocationID, resourceID string) ([]models.ComputeAllocationResourceMapping, error) {
	var mappings []models.ComputeAllocationResourceMapping
	err := (&sqlx.Tx{Tx: tx, Mapper: s.db.Mapper}).SelectContext(ctx, &mappings,
		`SELECT `+computeAllocationResourceMappingColumns+`
		 FROM compute_allocation_resource_mappings
		 WHERE compute_allocation_id = $1 AND compute_cluster_resource_id = $2
		 ORDER BY start_time FOR UPDATE`,
		allocationID, resourceID)
	return mappings, err
}

func (s *pgComputeAllocationResourceMappingStore) FindByAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationResourceMapping, error) {
	var mappings []models.ComputeAllocationResourceMapping
	err := s.db.SelectContext(ctx, &mappings,
		`SELECT `+computeAllocationResourceMappingColumns+`
		 FROM compute_allocation_resource_mappings
		 WHERE compute_allocation_id = $1
		 ORDER BY compute_cluster_resource_id, start_time`, allocationID)
	return mappings, err
}

func (s *pgComputeAllocationResourceMappingStore) FindByAllocationTx(ctx context.Context, tx *sql.Tx, allocationID string, lock RowLock) ([]models.ComputeAllocationResourceMapping, error) {
	var mappings []models.ComputeAllocationResourceMapping
	err := (&sqlx.Tx{Tx: tx, Mapper: s.db.Mapper}).SelectContext(ctx, &mappings,
		`SELECT `+computeAllocationResourceMappingColumns+`
		 FROM compute_allocation_resource_mappings
		 WHERE compute_allocation_id = $1
		 ORDER BY compute_cluster_resource_id, start_time `+string(lock), allocationID)
	return mappings, err
}

func (s *pgComputeAllocationResourceMappingStore) FindResourcesByAllocation(ctx context.Context, allocationID string) ([]models.ComputeClusterResource, error) {
	var resources []models.ComputeClusterResource
	err := s.db.SelectContext(ctx, &resources,
		`SELECT DISTINCT r.id, r.name, r.resource_type, r.compute_cluster_id
		 FROM compute_cluster_resources r
		 JOIN compute_allocation_resource_mappings m
		     ON m.compute_cluster_resource_id = r.id
		 WHERE m.compute_allocation_id = $1 AND now() < m.end_time + INTERVAL '1 day'
		 ORDER BY r.name`, allocationID)
	if err != nil {
		return nil, err
	}
	return resources, nil
}

func (s *pgComputeAllocationResourceMappingStore) FindAllocationsByResource(ctx context.Context, resourceID string) ([]models.ComputeAllocation, error) {
	var allocs []models.ComputeAllocation
	err := s.db.SelectContext(ctx, &allocs,
		`SELECT `+computeAllocationColumns+`
		 FROM compute_allocations_with_period
		 WHERE id IN (SELECT compute_allocation_id FROM compute_allocation_resource_mappings WHERE compute_cluster_resource_id = $1)
		 ORDER BY name`, resourceID)
	if err != nil {
		return nil, err
	}
	return allocs, nil
}

func (s *pgComputeAllocationResourceMappingStore) Create(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationResourceMapping) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO compute_allocation_resource_mappings
		     (id, compute_allocation_id, compute_cluster_resource_id, su_amount, start_time, end_time)
		 VALUES ($1, $2, $3, $4, $5, $6)`,
		m.ID, m.ComputeAllocationID, m.ComputeClusterResourceID, m.SUAmount, m.StartTime, m.EndTime)
	return err
}

func (s *pgComputeAllocationResourceMappingStore) Update(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationResourceMapping) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE compute_allocation_resource_mappings
		    SET su_amount = $1, start_time = $2, end_time = $3
		  WHERE id = $4`,
		m.SUAmount, m.StartTime, m.EndTime, m.ID)
	return err
}

func (s *pgComputeAllocationResourceMappingStore) DeleteByID(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM compute_allocation_resource_mappings WHERE id = $1`, id)
	return err
}
