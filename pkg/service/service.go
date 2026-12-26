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

// Shared by connectors that call into core and reconcile on a schedule; core config sets these at startup.
var (
	CallTimeout       time.Duration
	ReconcileInterval time.Duration
	ReconcileTimeout  time.Duration
)

// Service is a high-level façade over the underlying stores. It wraps each
// mutating operation in a transaction so callers do not need to manage
// *sql.Tx themselves.
type Service struct {
	db                  *sqlx.DB
	eventBus            *events.Bus
	reservedUsernames   map[string]bool
	loginHosts          map[string]string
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

// New constructs a Service backed by the supplied database handle.
// Stores are instantiated internally using the default PostgreSQL implementations.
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

// NewWithStores constructs a Service from explicit stores. Useful for tests
// within this module — stores are an internal type and cannot be supplied by
// external callers.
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

func (s *Service) AuditTraces() store.AuditTraceStore {
	return s.auditTraces
}

func (s *Service) EventBus() *events.Bus {
	return s.eventBus
}

func (s *Service) SetAuditTraces(ts store.AuditTraceStore) {
	s.auditTraces = ts
}

// inTx runs fn inside a database transaction managed by the Service.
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

// newID returns a new identifier for a freshly created entity.
func newID() string {
	return uuid.NewString()
}

// nowUTC returns the current time in UTC.
func nowUTC() time.Time {
	return time.Now().UTC()
}

// utcDay is the UTC day t falls on, the form allocation dates are kept in.
func utcDay(t time.Time) time.Time { return t.UTC().Truncate(24 * time.Hour) }

// SetLoginHosts sets each cluster's login host, by cluster id.
func (s *Service) SetLoginHosts(hosts map[string]string) { s.loginHosts = hosts }

// LoginHost is the host users SSH to on the cluster.
func (s *Service) LoginHost(clusterID string) string { return s.loginHosts[clusterID] }
