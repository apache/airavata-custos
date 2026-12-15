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

// ComputeAllocationMembershipResourceQuotaHandler handles lifecycle
// events for membership resource quotas with a typed payload.
type ComputeAllocationMembershipResourceQuotaHandler func(ctx context.Context, quota models.ComputeAllocationMembershipResourceQuota) error

// SubscribeComputeAllocationMembershipResourceQuotaCreated registers a
// typed handler invoked whenever a
// compute_allocation_membership_resource_quota::create event is published.
func (b *Bus) SubscribeComputeAllocationMembershipResourceQuotaCreated(subscriber string, handler ComputeAllocationMembershipResourceQuotaHandler) {
	subscribeTyped(b, subscriber, ComputeAllocationMembershipResourceQuotaCreateEvent, handler)
}

// SubscribeComputeAllocationMembershipResourceQuotaUpdated registers a
// typed handler invoked whenever a
// compute_allocation_membership_resource_quota::update event is published.
func (b *Bus) SubscribeComputeAllocationMembershipResourceQuotaUpdated(subscriber string, handler ComputeAllocationMembershipResourceQuotaHandler) {
	subscribeTyped(b, subscriber, ComputeAllocationMembershipResourceQuotaUpdateEvent, handler)
}

// SubscribeComputeAllocationMembershipResourceQuotaDeleted registers a
// typed handler invoked whenever a
// compute_allocation_membership_resource_quota::delete event is published.
func (b *Bus) SubscribeComputeAllocationMembershipResourceQuotaDeleted(subscriber string, handler ComputeAllocationMembershipResourceQuotaHandler) {
	subscribeTyped(b, subscriber, ComputeAllocationMembershipResourceQuotaDeleteEvent, handler)
}
