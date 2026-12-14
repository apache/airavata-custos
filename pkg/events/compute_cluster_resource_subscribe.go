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

package events

import (
	"context"

	"github.com/apache/airavata-custos/pkg/models"
)

// ComputeClusterResourceHandler handles compute cluster resource lifecycle events with a typed payload.
type ComputeClusterResourceHandler func(ctx context.Context, resource models.ComputeClusterResource) error

// SubscribeComputeClusterResourceCreated registers a typed handler invoked whenever a
// compute_cluster_resource::create event is published. Events with payloads that are
// not a models.ComputeClusterResource (or *models.ComputeClusterResource) are dropped
// with a warning log.
func (b *Bus) SubscribeComputeClusterResourceCreated(subscriber string, handler ComputeClusterResourceHandler) {
	subscribeTyped(b, subscriber, ComputeClusterResourceCreateEvent, handler)
}

// SubscribeComputeClusterResourceUpdated registers a typed handler invoked whenever a
// compute_cluster_resource::update event is published.
func (b *Bus) SubscribeComputeClusterResourceUpdated(subscriber string, handler ComputeClusterResourceHandler) {
	subscribeTyped(b, subscriber, ComputeClusterResourceUpdateEvent, handler)
}

// SubscribeComputeClusterResourceDeleted registers a typed handler invoked whenever a
// compute_cluster_resource::delete event is published.
func (b *Bus) SubscribeComputeClusterResourceDeleted(subscriber string, handler ComputeClusterResourceHandler) {
	subscribeTyped(b, subscriber, ComputeClusterResourceDeleteEvent, handler)
}
