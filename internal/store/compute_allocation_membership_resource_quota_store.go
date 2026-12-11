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

const computeAllocationMembershipResourceQuotaColumns = "id, compute_allocation_membership_id, compute_allocation_resource_id, resource_amount"

type pgComputeAllocationMembershipResourceQuotaStore struct {
	db *sqlx.DB
}

// NewComputeAllocationMembershipResourceQuotaStore returns a PostgreSQL-backed
// ComputeAllocationMembershipResourceQuotaStore.
func NewComputeAllocationMembershipResourceQuotaStore(db *sqlx.DB) ComputeAllocationMembershipResourceQuotaStore {
	return &pgComputeAllocationMembershipResourceQuotaStore{db: db}
}

func (s *pgComputeAllocationMembershipResourceQuotaStore) FindByPair(ctx context.Context, membershipID, resourceID string) (*models.ComputeAllocationMembershipResourceQuota, error) {
	var o models.ComputeAllocationMembershipResourceQuota
	err := s.db.GetContext(ctx, &o,
		`SELECT `+computeAllocationMembershipResourceQuotaColumns+`
           FROM compute_allocation_membership_resource_quotas
          WHERE compute_allocation_membership_id = $1 AND compute_allocation_resource_id = $2`,
		membershipID, resourceID)
	if err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return nil, nil
		}
		return nil, err
	}
	return &o, nil
}

func (s *pgComputeAllocationMembershipResourceQuotaStore) FindByMembership(ctx context.Context, membershipID string) ([]models.ComputeAllocationMembershipResourceQuota, error) {
	var rows []models.ComputeAllocationMembershipResourceQuota
	err := s.db.SelectContext(ctx, &rows,
		`SELECT `+computeAllocationMembershipResourceQuotaColumns+`
           FROM compute_allocation_membership_resource_quotas
          WHERE compute_allocation_membership_id = $1
          ORDER BY compute_allocation_resource_id`, membershipID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgComputeAllocationMembershipResourceQuotaStore) Create(ctx context.Context, tx *sql.Tx, o *models.ComputeAllocationMembershipResourceQuota) error {
	_, err := tx.ExecContext(ctx,
		`INSERT INTO compute_allocation_membership_resource_quotas
             (id, compute_allocation_membership_id, compute_allocation_resource_id, resource_amount)
         VALUES ($1, $2, $3, $4)`,
		o.ID, o.ComputeAllocationMembershipID, o.ComputeAllocationResourceID, o.ResourceAmount)
	return err
}

func (s *pgComputeAllocationMembershipResourceQuotaStore) Update(ctx context.Context, tx *sql.Tx, o *models.ComputeAllocationMembershipResourceQuota) error {
	_, err := tx.ExecContext(ctx,
		`UPDATE compute_allocation_membership_resource_quotas
            SET compute_allocation_membership_id = $1,
                compute_allocation_resource_id   = $2,
                resource_amount                  = $3
          WHERE id = $4`,
		o.ComputeAllocationMembershipID, o.ComputeAllocationResourceID, o.ResourceAmount, o.ID)
	return err
}

func (s *pgComputeAllocationMembershipResourceQuotaStore) Delete(ctx context.Context, tx *sql.Tx, id string) error {
	_, err := tx.ExecContext(ctx,
		`DELETE FROM compute_allocation_membership_resource_quotas WHERE id = $1`, id)
	return err
}
