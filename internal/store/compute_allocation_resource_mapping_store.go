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

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/pkg/models"
)

const computeAllocationResourceMappingColumns = "id, compute_allocation_id, compute_cluster_resource_id, su_amount"

type pgComputeAllocationResourceMappingStore struct {
	db *sqlx.DB
}

// NewComputeAllocationResourceMappingStore returns a PostgreSQL-backed
// ComputeAllocationResourceMappingStore.
func NewComputeAllocationResourceMappingStore(db *sqlx.DB) ComputeAllocationResourceMappingStore {
	return &pgComputeAllocationResourceMappingStore{db: db}
}

func (s *pgComputeAllocationResourceMappingStore) FindByPair(ctx context.Context, allocationID, resourceID string) (*models.ComputeAllocationResourceMapping, error) {
	var m models.ComputeAllocationResourceMapping
	err := s.db.GetContext(ctx, &m,
		`SELECT `+computeAllocationResourceMappingColumns+`
		 FROM compute_allocation_resource_mappings
		 WHERE compute_allocation_id = $1 AND compute_cluster_resource_id = $2`,
		allocationID, resourceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &m, nil
}

func (s *pgComputeAllocationResourceMappingStore) FindByPairTx(ctx context.Context, tx *sql.Tx, allocationID, resourceID string) (*models.ComputeAllocationResourceMapping, error) {
	var m models.ComputeAllocationResourceMapping
	err := (&sqlx.Tx{Tx: tx, Mapper: s.db.Mapper}).GetContext(ctx, &m,
		`SELECT `+computeAllocationResourceMappingColumns+`
		 FROM compute_allocation_resource_mappings
		 WHERE compute_allocation_id = $1 AND compute_cluster_resource_id = $2`,
		allocationID, resourceID)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &m, nil
}

func (s *pgComputeAllocationResourceMappingStore) FindByAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationResourceMapping, error) {
	var mappings []models.ComputeAllocationResourceMapping
	err := s.db.SelectContext(ctx, &mappings,
		`SELECT `+computeAllocationResourceMappingColumns+`
		 FROM compute_allocation_resource_mappings
		 WHERE compute_allocation_id = $1
		 ORDER BY compute_cluster_resource_id`, allocationID)
	return mappings, err
}

func (s *pgComputeAllocationResourceMappingStore) FindResourcesByAllocation(ctx context.Context, allocationID string) ([]models.ComputeClusterResource, error) {
	var resources []models.ComputeClusterResource
	err := s.db.SelectContext(ctx, &resources,
		`SELECT r.id, r.name, r.resource_type, r.compute_cluster_id
		 FROM compute_cluster_resources r
		 JOIN compute_allocation_resource_mappings m
		     ON m.compute_cluster_resource_id = r.id
		 WHERE m.compute_allocation_id = $1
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
		 FROM compute_allocations
		 WHERE id IN (SELECT compute_allocation_id FROM compute_allocation_resource_mappings WHERE compute_cluster_resource_id = $1)
		 ORDER BY project_originated_id`, resourceID)
	if err != nil {
		return nil, err
	}
	return allocs, nil
}

func (s *pgComputeAllocationResourceMappingStore) Create(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationResourceMapping) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO compute_allocation_resource_mappings
		     (id, compute_allocation_id, compute_cluster_resource_id, su_amount)
		 VALUES ($1, $2, $3, $4)`,
		m.ID, m.ComputeAllocationID, m.ComputeClusterResourceID, m.SUAmount)
	return err
}

func (s *pgComputeAllocationResourceMappingStore) Update(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationResourceMapping) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE compute_allocation_resource_mappings
		    SET su_amount = $1
		  WHERE id = $2`,
		m.SUAmount, m.ID)
	return err
}

func (s *pgComputeAllocationResourceMappingStore) DeleteByPair(ctx context.Context, tx *sql.Tx, allocationID, resourceID string) error {
	_, err := tx.ExecContext(ctx,
		`DELETE FROM compute_allocation_resource_mappings
		 WHERE compute_allocation_id = $1 AND compute_cluster_resource_id = $2`,
		allocationID, resourceID)
	return err
}
