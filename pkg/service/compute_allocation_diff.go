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

package service

import (
	"context"
	"database/sql"
	"fmt"

	"github.com/apache/airavata-custos/pkg/models"
)

// recordMappingChange records a diff of mapping's SU change and the dates it left, within tx.
func (s *Service) recordMappingChange(ctx context.Context, tx *sql.Tx, mapping *models.ComputeAllocationResourceMapping, diffType string, suAmountDelta int64) error {
	return s.allocDiffs.Create(ctx, tx, &models.ComputeAllocationResourceMappingDiff{
		ID:                                 newID(),
		ComputeAllocationResourceMappingID: mapping.ID,
		DiffType:                           diffType,
		SUAmountDelta:                      suAmountDelta,
		StartTime:                          mapping.StartTime,
		EndTime:                            mapping.EndTime,
	})
}

// ListDiffsForAllocation returns every diff ever recorded against the given
// compute allocation, ordered chronologically by timestamp.
func (s *Service) ListDiffsForAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationResourceMappingDiff, error) {
	if allocationID == "" {
		return nil, fmt.Errorf("%w: compute_allocation_id is required", ErrInvalidInput)
	}
	diffs, err := s.allocDiffs.FindByAllocation(ctx, allocationID)
	if err != nil {
		return nil, fmt.Errorf("list diffs for allocation: %w", err)
	}
	return diffs, nil
}
