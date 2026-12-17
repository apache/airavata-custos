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

const computeClusterResourceColumns = "id, name, resource_type, compute_cluster_id"

type pgComputeClusterResourceStore struct {
	db *sqlx.DB
}

// NewComputeClusterResourceStore returns a PostgreSQL-backed
// ComputeClusterResourceStore.
func NewComputeClusterResourceStore(db *sqlx.DB) ComputeClusterResourceStore {
	return &pgComputeClusterResourceStore{db: db}
}

func (s *pgComputeClusterResourceStore) FindByID(ctx context.Context, id string) (*models.ComputeClusterResource, error) {
	var r models.ComputeClusterResource
	err := s.db.GetContext(ctx, &r,
		`SELECT `+computeClusterResourceColumns+` FROM compute_cluster_resources WHERE id = $1`, id)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

func (s *pgComputeClusterResourceStore) FindByIDTx(ctx context.Context, tx *sql.Tx, id string) (*models.ComputeClusterResource, error) {
	var r models.ComputeClusterResource
	err := (&sqlx.Tx{Tx: tx, Mapper: s.db.Mapper}).GetContext(ctx, &r,
		`SELECT `+computeClusterResourceColumns+` FROM compute_cluster_resources WHERE id = $1`, id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &r, nil
}

func (s *pgComputeClusterResourceStore) FindByNameAndCluster(ctx context.Context, name, clusterID string) (*models.ComputeClusterResource, error) {
	var r models.ComputeClusterResource
	err := s.db.GetContext(ctx, &r,
		`SELECT `+computeClusterResourceColumns+`
		 FROM compute_cluster_resources
		 WHERE name = $1 AND compute_cluster_id = $2`, name, clusterID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &r, nil
}

func (s *pgComputeClusterResourceStore) FindByTypeAndCluster(ctx context.Context, resourceType, clusterID string) ([]models.ComputeClusterResource, error) {
	var resources []models.ComputeClusterResource
	err := s.db.SelectContext(ctx, &resources,
		`SELECT `+computeClusterResourceColumns+`
		 FROM compute_cluster_resources
		 WHERE resource_type = $1 AND compute_cluster_id = $2
		 ORDER BY name`, resourceType, clusterID)
	if err != nil {
		return nil, err
	}
	return resources, nil
}

func (s *pgComputeClusterResourceStore) List(ctx context.Context) ([]models.ComputeClusterResource, error) {
	var resources []models.ComputeClusterResource
	err := s.db.SelectContext(ctx, &resources,
		`SELECT `+computeClusterResourceColumns+` FROM compute_cluster_resources ORDER BY name`)
	if err != nil {
		return nil, err
	}
	return resources, nil
}

func (s *pgComputeClusterResourceStore) ListSummaries(ctx context.Context) ([]ComputeClusterResourceSummary, error) {
	var rows []ComputeClusterResourceSummary
	err := s.db.SelectContext(ctx, &rows,
		`SELECT r.id, r.name, r.resource_type, r.compute_cluster_id,
		        COALESCE(m.allocation_count, 0) AS allocation_count,
		        COALESCE(m.total_allocated, 0)  AS allocated_su_amount,
		        COALESCE(u.total_used_su, 0)    AS used_su_amount,
		        COALESCE(rt.rate_count, 0)      AS rate_count
		 FROM compute_cluster_resources r
		 LEFT JOIN (SELECT compute_cluster_resource_id, COUNT(DISTINCT compute_allocation_id) AS allocation_count, SUM(su_amount) AS total_allocated
		            FROM active_compute_allocation_resource_mappings
		            GROUP BY compute_cluster_resource_id) m ON m.compute_cluster_resource_id = r.id
		 LEFT JOIN (SELECT compute_cluster_resource_id, SUM(used_su_amount) AS total_used_su
		            FROM compute_allocation_usages
		            GROUP BY compute_cluster_resource_id) u ON u.compute_cluster_resource_id = r.id
		 LEFT JOIN (SELECT compute_cluster_resource_id, COUNT(*) AS rate_count
		            FROM compute_cluster_resource_rates
		            GROUP BY compute_cluster_resource_id) rt ON rt.compute_cluster_resource_id = r.id
		 ORDER BY r.name`)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgComputeClusterResourceStore) Create(ctx context.Context, tx *sql.Tx, r *models.ComputeClusterResource) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO compute_cluster_resources (id, name, resource_type, compute_cluster_id)
		 VALUES ($1, $2, $3, $4)`,
		r.ID, r.Name, r.ResourceType, r.ComputeClusterID)
	return err
}

func (s *pgComputeClusterResourceStore) Update(ctx context.Context, tx *sql.Tx, r *models.ComputeClusterResource) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE compute_cluster_resources
		 SET name = $1, resource_type = $2, compute_cluster_id = $3
		 WHERE id = $4`,
		r.Name, r.ResourceType, r.ComputeClusterID, r.ID)
	return err
}

func (s *pgComputeClusterResourceStore) Delete(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx, `DELETE FROM compute_cluster_resources WHERE id = $1`, id)
	return err
}
