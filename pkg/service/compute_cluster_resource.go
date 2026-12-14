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

	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// CreateComputeClusterResource persists a new compute cluster resource.
// If resource.ID is empty a new UUID is generated.
func (s *Service) CreateComputeClusterResource(ctx context.Context, resource *models.ComputeClusterResource) (*models.ComputeClusterResource, error) {
	if resource == nil {
		return nil, fmt.Errorf("%w: compute cluster resource is nil", ErrInvalidInput)
	}
	if resource.Name == "" {
		return nil, fmt.Errorf("%w: resource name is required", ErrInvalidInput)
	}
	if resource.ResourceType == "" {
		return nil, fmt.Errorf("%w: resource_type is required", ErrInvalidInput)
	}
	if resource.ComputeClusterID == "" {
		return nil, fmt.Errorf("%w: compute_cluster_id is required", ErrInvalidInput)
	}
	if cluster, err := s.clusters.FindByID(ctx, resource.ComputeClusterID); err != nil {
		return nil, fmt.Errorf("lookup compute cluster: %w", err)
	} else if cluster == nil {
		return nil, fmt.Errorf("%w: compute cluster %q not found", ErrInvalidInput, resource.ComputeClusterID)
	}
	if resource.ID == "" {
		resource.ID = newID()
	}

	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.resources.Create(ctx, tx, resource); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeClusterResourceCreateEvent, resource)
	}); err != nil {
		return nil, fmt.Errorf("create compute cluster resource: %w", err)
	}
	return resource, nil
}

// GetComputeClusterResource retrieves a compute cluster resource by its ID.
// Returns ErrNotFound when no resource matches.
func (s *Service) GetComputeClusterResource(ctx context.Context, id string) (*models.ComputeClusterResource, error) {
	r, err := s.resources.FindByID(ctx, id)
	if err != nil {
		return nil, fmt.Errorf("get compute cluster resource: %w", err)
	}
	if r == nil {
		return nil, ErrNotFound
	}
	return r, nil
}

// GetComputeClusterResourceByNameAndCluster retrieves a compute allocation
// resource by its name within a given compute cluster. Returns ErrNotFound
// when no resource matches.
func (s *Service) GetComputeClusterResourceByNameAndCluster(ctx context.Context, name, clusterID string) (*models.ComputeClusterResource, error) {
	if name == "" {
		return nil, fmt.Errorf("%w: resource name is required", ErrInvalidInput)
	}
	if clusterID == "" {
		return nil, fmt.Errorf("%w: compute_cluster_id is required", ErrInvalidInput)
	}
	r, err := s.resources.FindByNameAndCluster(ctx, name, clusterID)
	if err != nil {
		return nil, fmt.Errorf("get compute cluster resource by name and cluster: %w", err)
	}
	if r == nil {
		return nil, ErrNotFound
	}
	return r, nil
}

// ListComputeClusterResources returns every compute cluster resource.
func (s *Service) ListComputeClusterResources(ctx context.Context) ([]models.ComputeClusterResource, error) {
	resources, err := s.resources.List(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compute cluster resources: %w", err)
	}
	return resources, nil
}

// ListComputeClusterResourceSummaries returns every resource with its
// aggregate allocation, usage, and rate figures.
func (s *Service) ListComputeClusterResourceSummaries(ctx context.Context) ([]store.ComputeClusterResourceSummary, error) {
	rows, err := s.resources.ListSummaries(ctx)
	if err != nil {
		return nil, fmt.Errorf("list compute cluster resource summaries: %w", err)
	}
	return rows, nil
}

// ListComputeClusterResourcesByTypeAndCluster returns all resources of the
// given type on the given compute cluster.
func (s *Service) ListComputeClusterResourcesByTypeAndCluster(ctx context.Context, resourceType, clusterID string) ([]models.ComputeClusterResource, error) {
	if resourceType == "" {
		return nil, fmt.Errorf("%w: resource_type is required", ErrInvalidInput)
	}
	if clusterID == "" {
		return nil, fmt.Errorf("%w: compute_cluster_id is required", ErrInvalidInput)
	}
	resources, err := s.resources.FindByTypeAndCluster(ctx, resourceType, clusterID)
	if err != nil {
		return nil, fmt.Errorf("list compute cluster resources by type and cluster: %w", err)
	}
	return resources, nil
}

// UpdateComputeClusterResource persists changes to an existing resource.
func (s *Service) UpdateComputeClusterResource(ctx context.Context, resource *models.ComputeClusterResource) error {
	if resource == nil || resource.ID == "" {
		return fmt.Errorf("%w: compute cluster resource id is required", ErrInvalidInput)
	}
	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.resources.Update(ctx, tx, resource); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeClusterResourceUpdateEvent, resource)
	}); err != nil {
		return fmt.Errorf("update compute cluster resource: %w", err)
	}
	return nil
}

// DeleteComputeClusterResource removes a compute cluster resource by ID.
func (s *Service) DeleteComputeClusterResource(ctx context.Context, id string) error {
	if id == "" {
		return fmt.Errorf("%w: compute cluster resource id is required", ErrInvalidInput)
	}
	resource, err := s.resources.FindByID(ctx, id)
	if err != nil {
		return fmt.Errorf("lookup compute cluster resource: %w", err)
	}
	if resource == nil {
		return ErrNotFound
	}
	if err := s.inTx(ctx, func(tx *sql.Tx) error {
		if err := s.resources.Delete(ctx, tx, id); err != nil {
			return err
		}
		return s.eventBus.Publish(ctx, tx, events.ComputeClusterResourceDeleteEvent, resource)
	}); err != nil {
		return fmt.Errorf("delete compute cluster resource: %w", err)
	}
	return nil
}
