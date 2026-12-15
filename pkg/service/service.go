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
	"encoding/json"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/internal/db"
	"github.com/apache/airavata-custos/internal/store"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/models"
)

// Service is the façade over the stores. Each mutating operation runs in its
// own transaction, so callers never manage a *sql.Tx.
type Service struct {
	db                  *sqlx.DB
	eventBus            *events.Bus
	reservedUsernames   map[string]bool
	orgs                store.OrganizationStore
	users               store.UserStore
	projs               store.ProjectStore
	clusters            store.ComputeClusterStore
	clusterUsers        store.ComputeClusterUserStore
	allocs              store.ComputeAllocationStore
	resources           store.ComputeClusterResourceStore
	resourceMappings    store.ComputeAllocationResourceMappingStore
	resourceRates       store.ComputeClusterResourceRateStore
	allocDiffs          store.ComputeAllocationDiffStore
	changeRequests      store.ComputeAllocationChangeRequestStore
	changeRequestEvents store.ComputeAllocationChangeRequestEventStore
	allocMemberships    store.ComputeAllocationMembershipStore
	projectMemberships  store.ProjectMembershipStore
	membershipQuotas    store.ComputeAllocationMembershipResourceQuotaStore
	usages              store.ComputeAllocationUsageStore
	userIdentities      store.UserIdentityStore
	auditEvents         store.AuditEventStore
	userPrivileges      store.UserPrivilegeStore
	roles               store.RoleStore
	userRoles           store.UserRoleStore
	agreements          store.UserAgreementStore
	acceptances         store.UserAgreementAcceptanceStore
	auditTraces         store.AuditTraceStore
	serviceAccounts     store.ServiceAccountStore
	storages            store.StorageStore
	storageTargets      map[string]map[models.StorageType]models.StorageTarget
	claimedClusters     map[string]StorageUsage
	storageHolders      map[models.StorageType]StorageHolderOf
	claimedMu           sync.RWMutex // connectors claim clusters while others already run
	identityCache       *identityCache
}

// New returns a Service backed by the PostgreSQL stores on database.
func New(database *sqlx.DB, eventBus *events.Bus) *Service {
	return &Service{
		db:                  database,
		eventBus:            eventBus,
		reservedUsernames:   map[string]bool{},
		orgs:                store.NewOrganizationStore(database),
		users:               store.NewUserStore(database),
		projs:               store.NewProjectStore(database),
		clusters:            store.NewComputeClusterStore(database),
		clusterUsers:        store.NewComputeClusterUserStore(database),
		allocs:              store.NewComputeAllocationStore(database),
		resources:           store.NewComputeClusterResourceStore(database),
		resourceMappings:    store.NewComputeAllocationResourceMappingStore(database),
		resourceRates:       store.NewComputeClusterResourceRateStore(database),
		allocDiffs:          store.NewComputeAllocationDiffStore(database),
		changeRequests:      store.NewComputeAllocationChangeRequestStore(database),
		changeRequestEvents: store.NewComputeAllocationChangeRequestEventStore(database),
		allocMemberships:    store.NewComputeAllocationMembershipStore(database),
		projectMemberships:  store.NewProjectMembershipStore(database),
		membershipQuotas:    store.NewComputeAllocationMembershipResourceQuotaStore(database),
		usages:              store.NewComputeAllocationUsageStore(database),
		userIdentities:      store.NewUserIdentityStore(database),
		auditEvents:         store.NewAuditEventStore(database),
		userPrivileges:      store.NewUserPrivilegeStore(database),
		roles:               store.NewRoleStore(database),
		userRoles:           store.NewUserRoleStore(database),
		agreements:          store.NewUserAgreementStore(database),
		acceptances:         store.NewUserAgreementAcceptanceStore(database),
		auditTraces:         store.NewAuditTraceStore(database),
		serviceAccounts:     store.NewServiceAccountStore(database),
		storages:            store.NewStorageStore(database),
		claimedClusters:     map[string]StorageUsage{},
		storageHolders:      map[models.StorageType]StorageHolderOf{},
		identityCache:       newIdentityCache(),
	}
}

// NewWithStores returns a Service on the given stores, for tests in this module;
// stores are internal, so external callers cannot supply them.
func NewWithStores(
	database *sqlx.DB,
	eventBus *events.Bus,
	orgs store.OrganizationStore,
	users store.UserStore,
	projs store.ProjectStore,
	clusters store.ComputeClusterStore,
	clusterUsers store.ComputeClusterUserStore,
	allocs store.ComputeAllocationStore,
	resources store.ComputeClusterResourceStore,
	resourceMappings store.ComputeAllocationResourceMappingStore,
	resourceRates store.ComputeClusterResourceRateStore,
	allocDiffs store.ComputeAllocationDiffStore,
	changeRequests store.ComputeAllocationChangeRequestStore,
	changeRequestEvents store.ComputeAllocationChangeRequestEventStore,
	membershipQuotas store.ComputeAllocationMembershipResourceQuotaStore,
	allocMemberships store.ComputeAllocationMembershipStore,
	projectMemberships store.ProjectMembershipStore,
	usages store.ComputeAllocationUsageStore,
	userIdentities store.UserIdentityStore,
	auditEvents store.AuditEventStore,
	userPrivileges store.UserPrivilegeStore,
	roles store.RoleStore,
	userRoles store.UserRoleStore,
	agreements store.UserAgreementStore,
	acceptances store.UserAgreementAcceptanceStore,
) *Service {
	return &Service{
		db:                  database,
		eventBus:            eventBus,
		orgs:                orgs,
		users:               users,
		projs:               projs,
		clusters:            clusters,
		clusterUsers:        clusterUsers,
		allocs:              allocs,
		resources:           resources,
		resourceMappings:    resourceMappings,
		resourceRates:       resourceRates,
		allocDiffs:          allocDiffs,
		changeRequests:      changeRequests,
		changeRequestEvents: changeRequestEvents,
		membershipQuotas:    membershipQuotas,
		allocMemberships:    allocMemberships,
		projectMemberships:  projectMemberships,
		usages:              usages,
		userIdentities:      userIdentities,
		auditEvents:         auditEvents,
		userPrivileges:      userPrivileges,
		roles:               roles,
		userRoles:           userRoles,
		agreements:          agreements,
		acceptances:         acceptances,
		auditTraces:         store.NewAuditTraceStore(database),
		serviceAccounts:     store.NewServiceAccountStore(database),
		storages:            store.NewStorageStore(database),
		claimedClusters:     map[string]StorageUsage{},
		storageHolders:      map[models.StorageType]StorageHolderOf{},
		identityCache:       newIdentityCache(),
	}
}

// AuditTraces returns the audit trace store.
func (s *Service) AuditTraces() store.AuditTraceStore {
	return s.auditTraces
}

// EventBus returns the bus the service publishes events on.
func (s *Service) EventBus() *events.Bus {
	return s.eventBus
}

// SetAuditTraces replaces the audit trace store.
func (s *Service) SetAuditTraces(ts store.AuditTraceStore) {
	s.auditTraces = ts
}

// inTx runs fn in one database transaction.
func (s *Service) inTx(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return db.TxFn(ctx, s.db, fn)
}

func (s *Service) writeAuditTx(ctx context.Context, tx *sql.Tx, entityType, eventType, entityID string, details map[string]any) error {
	// Record the service account too when one made the request.
	if caller := identity.CallerFromContext(ctx); caller != nil && caller.IsServiceAccount() {
		details["service_account_key"] = caller.ServiceAccountKey
	}
	payload, err := json.Marshal(details)
	if err != nil {
		return fmt.Errorf("marshal audit details: %w", err)
	}
	return s.auditEvents.Create(ctx, tx, &models.AuditEvent{
		ID:         newID(),
		EventType:  eventType,
		EventTime:  nowUTC(),
		EntityID:   entityID,
		EntityType: entityType,
		Details:    string(payload),
	})
}

func newID() string {
	return uuid.NewString()
}

func nowUTC() time.Time {
	return time.Now().UTC()
}
