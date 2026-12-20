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
	"database/sql"
	"fmt"
	"strings"
	"time"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/applied"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// The Slurm account for an allocation, named after its project. Slurm wants lowercase names in its accounting database.
func slurmAccount(projectOriginatedID string) string {
	return strings.ToLower(projectOriginatedID)
}

// requireSlurmAccount refuses an allocation event without its project's name, as an empty account filter matches the whole cluster.
func requireSlurmAccount(allocation models.ComputeAllocation) error {
	if allocation.ProjectOriginatedID == "" {
		return fmt.Errorf("compute allocation %s carries no project originated_id", allocation.ID)
	}
	return nil
}

// SlurmClient is the subset of the REST client the subscribers use.
type SlurmClient interface {
	CreateAccount(a client.Account, cluster string) error
	UpsertAssociation(a client.Association) error
	SetDefaultAccount(ctx context.Context, cluster, user, account string) error
	ListAssociations(f client.AssocFilter) ([]client.Association, error)
	DeleteAssociation(f client.AssocFilter) error
	DeleteUser(name string) error
}

// AppliedStore keeps what Custos last wrote to each member association.
type AppliedStore interface {
	Association(ctx context.Context, cluster, account, user string) (map[string]string, error)
	SetAssociation(ctx context.Context, cluster, account, user string, state map[string]string) error
	RaiseConflict(ctx context.Context, cluster, account, user, by string, publish func(*sql.Tx) error) (owner bool, err error)
}

type AssociationSubscriber struct {
	slurmClient       SlurmClient
	eventBus          *events.Bus
	coreService       service.CoreService
	appliedStore      AppliedStore // Nil checks no association for changes made in SLURM.
	reconcileInterval time.Duration
	provisionGrace    time.Duration
	name              string
}

func NewAssociationSubscriber(slurmClient SlurmClient, eventBus *events.Bus, coreService service.CoreService, reconcileInterval, provisionGrace time.Duration) *AssociationSubscriber {
	return &AssociationSubscriber{
		slurmClient:       slurmClient,
		eventBus:          eventBus,
		coreService:       coreService,
		reconcileInterval: reconcileInterval,
		provisionGrace:    provisionGrace,
	}
}

// TrackApplied keeps what Custos last wrote in database, so every member association write checks SLURM against it.
func (a *AssociationSubscriber) TrackApplied(database *sqlx.DB) error {
	store, err := applied.Open(database)
	if err != nil {
		return err
	}
	a.appliedStore = store
	return nil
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
	a.eventBus.SubscribeComputeAllocationMembershipResourceQuotaCreated(subscriber, a.handleComputeAllocationMembershipResourceQuotaCreated)
	a.eventBus.SubscribeComputeAllocationMembershipResourceQuotaUpdated(subscriber, a.handleComputeAllocationMembershipResourceQuotaUpdated)
	a.eventBus.SubscribeComputeAllocationMembershipResourceQuotaDeleted(subscriber, a.handleComputeAllocationMembershipResourceQuotaDeleted)
	a.eventBus.SubscribeComputeAllocationResourceMappingCreated(subscriber, a.handleComputeAllocationResourceMappingCreated)
	a.eventBus.SubscribeComputeAllocationResourceMappingUpdated(subscriber, a.handleComputeAllocationResourceMappingUpdated)
	a.eventBus.SubscribeComputeAllocationResourceMappingDeleted(subscriber, a.handleComputeAllocationResourceMappingDeleted)
	a.eventBus.SubscribeComputeClusterUserProvisioned(subscriber, a.handleComputeClusterUserProvisioned)
	a.eventBus.SubscribeComputeClusterUserDeleted(subscriber, a.handleComputeClusterUserDeleted)
	a.eventBus.Subscribe(subscriber, membershipConflictEvent, a.handleMembershipConflict)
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
