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

package subscribers

import (
	"context"
	"strings"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/qos"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// The Slurm account for an allocation. Slurm wants lowercase names in its accounting database.
func slurmAccount(allocationName string) string {
	return strings.ToLower(allocationName)
}

// SlurmClient is the subset of the REST client the subscribers use.
type SlurmClient interface {
	CreateAccount(a client.Account, cluster string) error
	UpsertAssociation(a client.Association) error
	SetDefaultAccount(cluster, user, account string) error
	ListAssociations(f client.AssocFilter) ([]client.Association, error)
	DeleteAssociation(f client.AssocFilter) error
	DeleteUser(name string) error
	GetQoS(name string) (*client.QoS, error)
	UpsertQoS(q client.QoS) error
	DeleteQoS(name string) error
	ListTRES() ([]client.TRES, error)
}

// QoSGrants reads the QoS an allocation and a member are granted.
type QoSGrants interface {
	// AllocationQoS returns the allocation's QoS names, empty when it grants none.
	AllocationQoS(ctx context.Context, allocationID string) ([]string, error)
	// MembershipQoS returns the member's own QoS names, nil when it inherits the allocation's.
	MembershipQoS(ctx context.Context, membershipID string) ([]string, error)
}

type AssociationSubscriber struct {
	slurmClient       SlurmClient
	eventBus          *events.Bus
	coreService       service.CoreService
	qosGrants         QoSGrants
	reconcileInterval time.Duration
	provisionGrace    time.Duration
	name              string
}

func NewAssociationSubscriber(slurmClient SlurmClient, eventBus *events.Bus, coreService service.CoreService, qosGrants QoSGrants, reconcileInterval, provisionGrace time.Duration) *AssociationSubscriber {
	return &AssociationSubscriber{
		slurmClient:       slurmClient,
		eventBus:          eventBus,
		coreService:       coreService,
		qosGrants:         qosGrants,
		reconcileInterval: reconcileInterval,
		provisionGrace:    provisionGrace,
	}
}

// RegisterSubscribers subscribes the handlers under the given subscriber name.
func (a *AssociationSubscriber) RegisterSubscribers(subscriber string) {
	a.name = subscriber
	a.eventBus.SubscribeComputeAllocationCreated(subscriber, a.handleComputeAllocationCreated)
	a.eventBus.SubscribeComputeAllocationDeleted(subscriber, a.handleComputeAllocationDeleted)
	a.eventBus.SubscribeComputeAllocationUpdated(subscriber, a.handleComputeAllocationUpdated)
	a.eventBus.SubscribeComputeAllocationMembershipCreated(subscriber, a.handleComputeAllocationMembershipCreated)
	a.eventBus.SubscribeComputeAllocationMembershipUpdated(subscriber, a.handleComputeAllocationMembershipUpdated)
	a.eventBus.SubscribeComputeAllocationMembershipDeleted(subscriber, a.handleComputeAllocationMembershipDeleted)
	a.eventBus.SubscribeComputeClusterUpdated(subscriber, a.handleComputeClusterUpdated)
	a.eventBus.SubscribeComputeClusterUserDeleted(subscriber, a.handleComputeClusterUserDeleted)
	events.SubscribeTyped(a.eventBus, subscriber, qos.CreateEvent, a.handleQoSCreated)
	events.SubscribeTyped(a.eventBus, subscriber, qos.UpdateEvent, a.handleQoSUpdated)
	events.SubscribeTyped(a.eventBus, subscriber, qos.DeleteEvent, a.handleQoSDeleted)
	// A grant change rewrites the same associations an allocation or membership update does.
	events.SubscribeTyped(a.eventBus, subscriber, qos.AllocationGrantEvent, a.handleAllocationQoSGranted)
	events.SubscribeTyped(a.eventBus, subscriber, qos.MembershipGrantEvent, a.handleMembershipQoSGranted)
}

func (a *AssociationSubscriber) recordAuditEvent(ctx context.Context, eventType, entityType, entityId, message string) {
	auditEvent := &models.AuditEvent{
		EventType:  eventType,
		EntityID:   entityId,
		EntityType: entityType,
		Details:    message,
		EventTime:  time.Now(),
	}
	a.coreService.CreateAuditEvent(ctx, auditEvent)
}
