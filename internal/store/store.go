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
	"time"

	"github.com/apache/airavata-custos/pkg/models"
)

// UserListFilter narrows a user listing; an empty field matches every user.
type UserListFilter struct {
	Query          string // substring of the email, first, last or full name
	RoleID         string // users granted this role
	IdentitySource string // users with an external identity from this source
}

// UserStore defines persistence operations for users.
type UserStore interface {
	// FindByID returns the user with the given ID, or nil if not found.
	FindByID(ctx context.Context, id string) (*models.User, error)
	// FindByIDTx returns the user read in tx under lock, or nil if not found.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string, lock RowLock) (*models.User, error)
	// FindByEmail returns the user with the given email, or nil if not found.
	FindByEmail(ctx context.Context, email string) (*models.User, error)
	// List returns a page of users ordered by sort, plus the total count.
	List(ctx context.Context, filter UserListFilter, sort string, limit, offset int) ([]models.User, int, error)
	// GetUserByOIDCSub returns the user owning the user_identities row whose
	// oidc_sub matches or nil if no row links the given subject.
	GetUserByOIDCSub(ctx context.Context, oidcSub string) (*models.User, error)
	// FindByOrganization returns all users belonging to the given organization.
	FindByOrganization(ctx context.Context, organizationID string) ([]models.User, error)
	// Create inserts a new user within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, u *models.User) error
	// Update replaces mutable fields of an existing user within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, u *models.User) error
	// UpdateStatus sets the lifecycle status of an existing user within the provided transaction.
	UpdateStatus(ctx context.Context, tx *sql.Tx, id string, status models.UserStatus) error
	// Delete removes a user by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// OrganizationStore defines persistence operations for organizations.
type OrganizationStore interface {
	// FindByID returns the organization with the given ID, or nil if not found.
	FindByID(ctx context.Context, id string) (*models.Organization, error)
	// FindByOriginatedID returns the organization matching the external originated ID, or nil if not found.
	FindByOriginatedID(ctx context.Context, originatedID string) (*models.Organization, error)
	// List returns a page of organizations ordered by name, plus the total count.
	List(ctx context.Context, limit, offset int) ([]models.Organization, int, error)
	// Create inserts a new organization within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, o *models.Organization) error
	// Update replaces mutable fields of an existing organization within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, o *models.Organization) error
	// Delete removes an organization by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// ComputeClusterStore defines persistence operations for compute clusters.
type ComputeClusterStore interface {
	// FindByID returns the cluster with the given ID, or nil if not found.
	FindByID(ctx context.Context, id string) (*models.ComputeCluster, error)
	// FindByIDTx is FindByID locked in tx, so concurrent allocation creates pick different group names.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string) (*models.ComputeCluster, error)
	// FindByName returns the cluster with the given name, or nil if not found.
	FindByName(ctx context.Context, name string) (*models.ComputeCluster, error)
	// List returns all compute clusters.
	List(ctx context.Context) ([]models.ComputeCluster, error)
	// Create inserts a new cluster within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, c *models.ComputeCluster) error
	// Update replaces mutable fields of an existing cluster within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, c *models.ComputeCluster) error
	// Delete removes a cluster by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// ComputeClusterUserStore defines persistence operations for the mapping of
// a Custos user to their local account on a compute cluster.
type ComputeClusterUserStore interface {
	// FindByID returns the mapping with the given ID, or nil if not found.
	FindByID(ctx context.Context, id string) (*models.ComputeClusterUser, error)
	// FindByIDTx returns the mapping locked FOR UPDATE in tx, or nil if not found.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string) (*models.ComputeClusterUser, error)
	// FindByPair returns the mapping for a (compute_cluster_id, user_id) pair, or nil if absent.
	FindByPair(ctx context.Context, clusterID, userID string) (*models.ComputeClusterUser, error)
	// FindByClusterAndLocalUsername returns the mapping for a (local_username, compute_cluster_id) pair, or nil if absent.
	FindByClusterAndLocalUsername(ctx context.Context, clusterID, localUsername string) (*models.ComputeClusterUser, error)
	// FindByCluster returns every user mapping for the given compute cluster.
	FindByCluster(ctx context.Context, clusterID string) ([]models.ComputeClusterUser, error)
	// FindByUser returns every cluster mapping held by the given Custos user.
	FindByUser(ctx context.Context, userID string) ([]models.ComputeClusterUser, error)
	// FindByUserTx returns the user's mappings locked FOR UPDATE in tx, ordered by compute_cluster_id.
	FindByUserTx(ctx context.Context, tx *sql.Tx, userID string) ([]models.ComputeClusterUser, error)
	// ListByApprovalStatus returns mappings joined with the user, cluster and allocation, plus the total. Empty status or filter fields match all.
	ListByApprovalStatus(ctx context.Context, status models.ComputeClusterUserApproval, filter UserListFilter, limit, offset int) ([]ComputeClusterUserWithUser, int, error)
	// Create inserts a new mapping within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, c *models.ComputeClusterUser) error
	// Review records the admin's decision on the mapping within the provided transaction.
	Review(ctx context.Context, tx *sql.Tx, id string, status models.ComputeClusterUserApproval, reviewedBy, note string, at time.Time) error
	// Update replaces mutable fields of an existing mapping within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, c *models.ComputeClusterUser) error
	// MarkProvisioned stamps provisioned_at within the provided transaction and returns true only the first time.
	MarkProvisioned(ctx context.Context, tx *sql.Tx, id string, at time.Time) (bool, error)
	// ReassignUser moves every mapping owned by fromUserID over to toUserID,
	// dropping fromUserID's rows on clusters where toUserID already has one.
	ReassignUser(ctx context.Context, tx *sql.Tx, fromUserID, toUserID string) error
	// Delete removes a mapping by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// UserIdentityStore defines persistence operations for the bindings between
// Custos users and identifiers issued by external systems (ACCESS, NAIRR,
// CILogon, etc.).
type UserIdentityStore interface {
	// FindByID returns the user identity with the given ID, or nil if not found.
	FindByID(ctx context.Context, id string) (*models.UserIdentity, error)
	// FindBySourceAndExternalID returns the binding for the given (source, external_id) pair, or nil if absent.
	FindBySourceAndExternalID(ctx context.Context, source, externalID string) (*models.UserIdentity, error)
	// FindByOIDCSub returns the first binding matching the given OIDC subject, or nil if none.
	FindByOIDCSub(ctx context.Context, oidcSub string) (*models.UserIdentity, error)
	// FindByUser returns every user identity bound to the given user, ordered by created_at.
	FindByUser(ctx context.Context, userID string) ([]models.UserIdentity, error)
	// FindByUserAndSource returns the binding for (user, source), or nil if absent.
	FindByUserAndSource(ctx context.Context, userID, source string) (*models.UserIdentity, error)
	// Create inserts a new user identity within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, e *models.UserIdentity) error
	// Update replaces mutable fields of an existing user identity within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, e *models.UserIdentity) error
	// ReassignUser moves every user identity owned by fromUserID over to toUserID.
	ReassignUser(ctx context.Context, tx *sql.Tx, fromUserID, toUserID string) error
	// Delete removes a user identity by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// ProjectStore defines persistence operations for projects.
type ProjectStore interface {
	// FindByID returns the project with the given ID, or nil if not found.
	FindByID(ctx context.Context, id string) (*models.Project, error)
	// FindByIDTx returns the project read in tx under lock, or nil if not found.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string, lock RowLock) (*models.Project, error)
	// FindByOriginatedID returns the project matching the external originated ID, or nil if not found.
	FindByOriginatedID(ctx context.Context, originatedID string) (*models.Project, error)
	// Create inserts a new project within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, p *models.Project) error
	// Update replaces mutable fields of an existing project within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, p *models.Project) error
	// UpdateStatus sets the lifecycle status of an existing project within the provided transaction.
	UpdateStatus(ctx context.Context, tx *sql.Tx, id string, status models.ProjectStatus) error
	// ReassignPI changes project_pi_id from fromUserID to toUserID for every project.
	ReassignPI(ctx context.Context, tx *sql.Tx, fromUserID, toUserID string) error
	// Delete removes a project by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
	// FindByIDWithPI is FindByID joined with the PI user, so a single query
	// returns everything the portal needs to render a project header.
	FindByIDWithPI(ctx context.Context, id string) (*ProjectWithPI, error)
	// ListWithPI returns a filtered page of projects with the PI user joined,
	// plus the total count matching the filter (ignoring limit/offset).
	ListWithPI(ctx context.Context, f ProjectListFilter) ([]ProjectWithPI, int, error)
	// ListWithPIForParticipant returns the projects the user has a role on, PI
	// joined, newest first.
	ListWithPIForParticipant(ctx context.Context, userID string) ([]ProjectWithPI, error)
}

// ProjectListFilter selects which projects ProjectStore.ListWithPI returns.
type ProjectListFilter struct {
	PIID        string
	Status      string
	Origination string // case-insensitive, e.g. access matches ACCESS
	Query       string
	Limit       int
	Offset      int
}

// ComputeAllocationStore defines persistence operations for compute allocations.
type ComputeAllocationStore interface {
	// FindByID returns the allocation with the given ID, or nil if not found.
	FindByID(ctx context.Context, id string) (*models.ComputeAllocation, error)
	// FindByIDTx returns the allocation read in tx under lock, or nil if not found.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string, lock RowLock) (*models.ComputeAllocation, error)
	// FindByProject returns all allocations attached to the given project.
	FindByProject(ctx context.Context, projectID string) ([]models.ComputeAllocation, error)
	// FindByCluster returns all allocations attached to the given compute cluster.
	FindByCluster(ctx context.Context, clusterID string) ([]models.ComputeAllocation, error)
	// FindByClusterTx is FindByCluster inside the given transaction.
	FindByClusterTx(ctx context.Context, tx *sql.Tx, clusterID string) ([]models.ComputeAllocation, error)
	// LockByProjectAndCluster returns the project's allocations on the cluster, earliest first, locked until the transaction ends.
	LockByProjectAndCluster(ctx context.Context, tx *sql.Tx, projectID, clusterID string) ([]models.ComputeAllocation, error)
	// FindDue returns the project and cluster of each allocation that may start or end on the given day.
	FindDue(ctx context.Context, day time.Time) ([]models.ComputeAllocation, error)
	// Create inserts a new allocation within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, a *models.ComputeAllocation) error
	// Update replaces mutable fields of an existing allocation within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, a *models.ComputeAllocation) error
	// MarkGroupProvisioned stamps group_provisioned_at within the provided transaction and returns true only the first time.
	MarkGroupProvisioned(ctx context.Context, tx *sql.Tx, id string, at time.Time) (bool, error)
	// Delete removes an allocation by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
	// List returns a paginated, filtered slice of allocations plus the total
	// count matching the filter (ignoring limit/offset).
	List(ctx context.Context, f AllocationListFilter) ([]models.ComputeAllocation, int, error)
	// FindByParticipant returns the allocations where the user holds an active
	// membership, or a governance role on the parent project. Newest first.
	FindByParticipant(ctx context.Context, userID string) ([]models.ComputeAllocation, error)
	// RoleForUser returns the user's role on the allocation, a project-wide role
	// before MEMBER, or "" for none.
	RoleForUser(ctx context.Context, allocationID, userID string) (models.ProjectRole, error)
}

// RowLock is the lock a read in a transaction takes on the rows it returns.
type RowLock string

const (
	NoLock     RowLock = ""
	UpdateLock RowLock = "FOR UPDATE"
	// NoKeyUpdateLock still lets other transactions insert rows that reference the locked row.
	NoKeyUpdateLock RowLock = "FOR NO KEY UPDATE"
	ShareLock       RowLock = "FOR SHARE"
)

// AllocationListFilter selects which allocations ComputeAllocationStore.List returns.
type AllocationListFilter struct {
	ProjectID string
	Status    string
	Query     string
	Limit     int
	Offset    int
}

// ComputeClusterResourceSummary is a resource plus its aggregate
// allocation, usage, and rate figures.
type ComputeClusterResourceSummary struct {
	models.ComputeClusterResource
	AllocationCount int64   `json:"allocation_count" db:"allocation_count"`
	TotalAllocated  int64   `json:"total_allocated"  db:"total_allocated"`
	TotalUsedSU     float64 `json:"total_used_su"    db:"total_used_su"`
	RateCount       int64   `json:"rate_count"       db:"rate_count"`
}

// ComputeClusterResourceStore defines persistence operations for compute
// cluster resources (CPU, GPU, etc.).
type ComputeClusterResourceStore interface {
	// FindByID returns the resource with the given ID, or nil if not found.
	FindByID(ctx context.Context, id string) (*models.ComputeClusterResource, error)
	// FindByIDTx is FindByID inside the given transaction.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string) (*models.ComputeClusterResource, error)
	// FindByNameAndCluster returns the resource with the given name on the
	// given compute cluster, or nil if not found.
	FindByNameAndCluster(ctx context.Context, name, clusterID string) (*models.ComputeClusterResource, error)
	// FindByTypeAndCluster returns all resources of the given type on the
	// given compute cluster.
	FindByTypeAndCluster(ctx context.Context, resourceType, clusterID string) ([]models.ComputeClusterResource, error)
	// List returns all compute cluster resources.
	List(ctx context.Context) ([]models.ComputeClusterResource, error)
	// ListSummaries returns all resources with their aggregate allocation,
	// usage, and rate figures.
	ListSummaries(ctx context.Context) ([]ComputeClusterResourceSummary, error)
	// Create inserts a new resource within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, r *models.ComputeClusterResource) error
	// Update replaces mutable fields of an existing resource within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, r *models.ComputeClusterResource) error
	// Delete removes a resource by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// ComputeAllocationResourceMappingStore defines persistence operations for
// the join table linking compute allocations and compute cluster resources.
type ComputeAllocationResourceMappingStore interface {
	// FindByPair returns the mapping for a (allocation, resource) pair, or nil if absent.
	FindByPair(ctx context.Context, allocationID, resourceID string) (*models.ComputeAllocationResourceMapping, error)
	// FindByPairTx is FindByPair inside the given transaction.
	FindByPairTx(ctx context.Context, tx *sql.Tx, allocationID, resourceID string) (*models.ComputeAllocationResourceMapping, error)
	// FindByAllocation returns every mapping of the given allocation.
	FindByAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationResourceMapping, error)
	// FindResourcesByAllocation returns every resource attached to the given allocation.
	FindResourcesByAllocation(ctx context.Context, allocationID string) ([]models.ComputeClusterResource, error)
	// FindAllocationsByResource returns every allocation that has the given resource attached.
	FindAllocationsByResource(ctx context.Context, resourceID string) ([]models.ComputeAllocation, error)
	// Create inserts a new mapping within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationResourceMapping) error
	// Update replaces mutable fields of an existing mapping within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationResourceMapping) error
	// DeleteByPair removes the mapping for a (allocation, resource) pair within the provided transaction.
	DeleteByPair(ctx context.Context, tx *sql.Tx, allocationID, resourceID string) error
}

// ComputeClusterResourceRateStore defines persistence operations for
// the time-windowed rate at which a compute cluster resource is charged
// in Service Units.
type ComputeClusterResourceRateStore interface {
	// FindByID returns the rate with the given ID, or nil if it does not exist.
	FindByID(ctx context.Context, id string) (*models.ComputeClusterResourceRate, error)
	// FindByResource returns every rate ever defined for the given resource,
	// ordered by start_time ascending.
	FindByResource(ctx context.Context, resourceID string) ([]models.ComputeClusterResourceRate, error)
	// FindEffective returns the rate effective for the given resource at the
	// supplied instant (start_time <= at < end_time), or nil if none applies.
	FindEffective(ctx context.Context, resourceID string, at time.Time) (*models.ComputeClusterResourceRate, error)
	// Create inserts a new rate within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, r *models.ComputeClusterResourceRate) error
	// Update replaces mutable fields of an existing rate within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, r *models.ComputeClusterResourceRate) error
	// Delete removes a rate by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// ComputeAllocationDiffStore defines persistence operations for the
// append-only log of changes (SU updates, status changes, etc.) applied to a
// compute allocation.
type ComputeAllocationDiffStore interface {
	// FindByID returns the diff with the given ID, or nil if it does not exist.
	FindByID(ctx context.Context, id string) (*models.ComputeAllocationDiff, error)
	// FindByAllocation returns every diff ever recorded for the given allocation,
	// ordered by timestamp ascending.
	FindByAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationDiff, error)
	// FindLatestByAllocation returns the most recent diff for the given
	// allocation (highest timestamp), or nil if none exist.
	FindLatestByAllocation(ctx context.Context, allocationID string) (*models.ComputeAllocationDiff, error)
	// Create inserts a new diff within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, d *models.ComputeAllocationDiff) error
	// Delete removes a diff by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// ComputeAllocationChangeRequestStore defines persistence operations for
// user/admin requests to change a compute allocation (e.g. asking for more
// SUs or to change its status).
type ComputeAllocationChangeRequestStore interface {
	// FindByID returns the change request with the given ID, or nil if it does not exist.
	FindByID(ctx context.Context, id string) (*models.ComputeAllocationChangeRequest, error)
	// FindByIDTx returns the change request locked FOR UPDATE in tx, or nil if not found.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string) (*models.ComputeAllocationChangeRequest, error)
	// FindByAllocation returns every change request ever recorded against the
	// given allocation, ordered by timestamp ascending.
	FindByAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationChangeRequest, error)
	// FindByRequester returns every change request made by the given user,
	// ordered by timestamp ascending.
	FindByRequester(ctx context.Context, requesterID string) ([]models.ComputeAllocationChangeRequest, error)
	// Create inserts a new change request within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, c *models.ComputeAllocationChangeRequest) error
	// Update replaces mutable fields of an existing change request within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, c *models.ComputeAllocationChangeRequest) error
	// Delete removes a change request by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
	// List returns change requests filtered by the supplied criteria.
	List(ctx context.Context, f ChangeRequestListFilter) ([]models.ComputeAllocationChangeRequest, error)
}

// ChangeRequestListFilter selects which change request
// ComputeAllocationChangeRequestStore.List returns.
type ChangeRequestListFilter struct {
	Status string
	Limit  int
}

// ComputeAllocationChangeRequestEventStore defines persistence operations
// for the append-only audit trail of state transitions applied to a
// ComputeAllocationChangeRequest.
type ComputeAllocationChangeRequestEventStore interface {
	// FindByID returns the event with the given ID, or nil if it does not exist.
	FindByID(ctx context.Context, id string) (*models.ComputeAllocationChangeRequestEvent, error)
	// FindByChangeRequest returns every event recorded against the given
	// change request, ordered by timestamp ascending.
	FindByChangeRequest(ctx context.Context, changeRequestID string) ([]models.ComputeAllocationChangeRequestEvent, error)
	// FindLatestByChangeRequest returns the most recent event for the given
	// change request, or nil if none exist.
	FindLatestByChangeRequest(ctx context.Context, changeRequestID string) (*models.ComputeAllocationChangeRequestEvent, error)
	// Create inserts a new event within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, e *models.ComputeAllocationChangeRequestEvent) error
	// Delete removes an event by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// ProjectMembershipStore defines persistence operations for project-level
// governance roles (CO_PI / ALLOCATION_MANAGER). MEMBER is derived from
// compute_allocation_memberships and not stored here.
type ProjectMembershipStore interface {
	// FindByPair returns the user's project-wide role (PI, CO_PI or
	// ALLOCATION_MANAGER), or nil if absent.
	FindByPair(ctx context.Context, projectID, userID string) (*models.ProjectMembership, error)
	// IsParticipant reports whether the user has any role on the project.
	IsParticipant(ctx context.Context, projectID, userID string) (bool, error)
	// Upsert inserts the (project, user) row or sets its role.
	Upsert(ctx context.Context, tx *sql.Tx, pm *models.ProjectMembership) error
	// Delete removes the (project, user) row.
	Delete(ctx context.Context, tx *sql.Tx, projectID, userID string) error
	// FindByUser returns the user's stored roles (CO_PI or ALLOCATION_MANAGER), ordered by project_id.
	FindByUser(ctx context.Context, userID string) ([]models.ProjectMembership, error)
}

// ComputeAllocationMembershipStore defines persistence operations for the
// per-user membership of a compute allocation, including the SU sub-allocation
// granted to that user and the membership lifecycle.
type ComputeAllocationMembershipStore interface {
	// FindByID returns the membership with the given ID, or nil if it does not exist.
	FindByID(ctx context.Context, id string) (*models.ComputeAllocationMembership, error)
	// FindByIDTx returns the membership locked FOR UPDATE in tx, or nil if not found.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string) (*models.ComputeAllocationMembership, error)
	// FindByPair returns the membership for a (allocation, user) pair, or nil if absent.
	FindByPair(ctx context.Context, allocationID, userID string) (*models.ComputeAllocationMembership, error)
	// FindByPairTx is FindByPair inside the given transaction.
	FindByPairTx(ctx context.Context, tx *sql.Tx, allocationID, userID string) (*models.ComputeAllocationMembership, error)
	// FindByUser returns every membership held by the given user, ordered by
	// start_time ascending.
	FindByUser(ctx context.Context, userID string) ([]models.ComputeAllocationMembership, error)
	// FindByAllocationWithUser returns the allocation's memberships joined with
	// users so each row carries display_name, email, and the user's project-wide
	// role (MEMBER by default).
	FindByAllocationWithUser(ctx context.Context, allocationID string) ([]ComputeAllocationMembershipWithUser, error)
	// FindByProjectWithUser returns one row per project member with their allocations.
	FindByProjectWithUser(ctx context.Context, projectID string) ([]ProjectMember, error)
	// Create inserts a new membership within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationMembership) error
	// Update replaces mutable fields of an existing membership within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, m *models.ComputeAllocationMembership) error
	// ReassignUser moves every membership owned by fromUserID over to toUserID,
	// dropping fromUserID's rows on allocations where toUserID already has one.
	ReassignUser(ctx context.Context, tx *sql.Tx, fromUserID, toUserID string) error
	// Delete removes a membership by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
	// MoveEndTime moves the end of the memberships that end with the allocation, before the allocation's own end moves.
	MoveEndTime(ctx context.Context, tx *sql.Tx, allocationID string, to time.Time) error
}

// ComputeAllocationMembershipResourceQuotaStore defines persistence
// operations for per-resource quotas of the SU amount granted to a
// compute allocation membership.
type ComputeAllocationMembershipResourceQuotaStore interface {
	// FindByPair returns the quota for a (membership, resource) pair, or nil if absent.
	FindByPair(ctx context.Context, membershipID, resourceID string) (*models.ComputeAllocationMembershipResourceQuota, error)
	// FindByMembership returns every quota recorded against the given membership.
	FindByMembership(ctx context.Context, membershipID string) ([]models.ComputeAllocationMembershipResourceQuota, error)
	// Create inserts a new quota within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, o *models.ComputeAllocationMembershipResourceQuota) error
	// Update replaces mutable fields of an existing quota within the provided transaction.
	Update(ctx context.Context, tx *sql.Tx, o *models.ComputeAllocationMembershipResourceQuota) error
	// Delete removes a quota by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// AuditEventStore defines persistence operations for the append-only log
// of audit events emitted as domain entities are created, updated, and
// deleted.
type AuditEventStore interface {
	// FindByID returns the audit event with the given ID, or nil if not found.
	FindByID(ctx context.Context, id string) (*models.AuditEvent, error)
	// FindByEntity returns every audit event recorded against the given entity,
	// ordered by event_time ascending.
	FindByEntity(ctx context.Context, entityID string) ([]models.AuditEvent, error)
	// FindByEventType returns every audit event of the given type, ordered by
	// event_time ascending.
	FindByEventType(ctx context.Context, eventType string) ([]models.AuditEvent, error)
	// ListAll returns every audit event ordered by event_time ascending.
	ListAll(ctx context.Context) ([]*models.AuditEvent, error)
	// Create inserts a new audit event within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, e *models.AuditEvent) error
	// Delete removes an audit event by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// EventDeliveryStore persists which subscriber listens to which event, each
// published event, and each event on its way to each subscriber.
type EventDeliveryStore interface {
	// SaveSubscription records the subscriber that listens to eventType. Saving the same pair again is a no-op.
	SaveSubscription(ctx context.Context, subscriber, eventType string) error
	// ListSubscriptions returns every saved subscription.
	ListSubscriptions(ctx context.Context) ([]models.EventSubscription, error)
	// DeleteSubscriptions removes every subscription of the given subscriber.
	DeleteSubscriptions(ctx context.Context, subscriber string) error
	// DeleteSubscription removes one subscriber's subscription to one event type.
	DeleteSubscription(ctx context.Context, subscriber, eventType string) error

	// CreateEvent inserts a published event within the provided transaction.
	CreateEvent(ctx context.Context, tx *sql.Tx, e *models.Event) error
	// CreateDelivery inserts one subscriber's delivery of an event within the provided transaction.
	CreateDelivery(ctx context.Context, tx *sql.Tx, d *models.EventDelivery) error
	// FindDeliveryByID returns the delivery with its event, or nil if not found.
	FindDeliveryByID(ctx context.Context, id string) (*models.PendingDelivery, error)
	// FindDueDeliveries returns pending deliveries for the given subscribers
	// whose next_run_at is at or before now, oldest first, each with its event.
	FindDueDeliveries(ctx context.Context, now time.Time, subscribers []string, limit int) ([]models.PendingDelivery, error)
	// ListDeliveries returns deliveries newest first, each with its event. An empty status or subscriber means any.
	ListDeliveries(ctx context.Context, status models.EventDeliveryStatus, subscriber string, limit int) ([]models.PendingDelivery, error)
	// CountDeliveriesBySubscriber returns how many deliveries each subscriber has in status.
	CountDeliveriesBySubscriber(ctx context.Context, status models.EventDeliveryStatus) (map[string]int, error)
	// MarkDeliverySucceeded records a successful delivery within the provided transaction, clearing its conflict.
	MarkDeliverySucceeded(ctx context.Context, tx *sql.Tx, id string, attempts int, finishedAt time.Time) error
	// MarkDeliveryRetry records a failed attempt and when to try again, within the provided transaction.
	MarkDeliveryRetry(ctx context.Context, tx *sql.Tx, id string, attempts int, nextRunAt time.Time, lastError string) error
	// MarkDeliveryFailed records that delivery has given up, within the provided transaction.
	MarkDeliveryFailed(ctx context.Context, tx *sql.Tx, id string, attempts int, lastError string, conflict models.ConflictDiffs, finishedAt time.Time) error
	// ResetDeliveryToPending makes a delivery due again with a fresh attempt count and the admin's resolution, within the provided transaction. The last error and conflict are kept. It reports false for a delivery no longer failed, or resolved with a conflict other than shown.
	ResetDeliveryToPending(ctx context.Context, tx *sql.Tx, id string, nextRunAt time.Time, resolution models.ConflictResolution, shown models.ConflictDiffs) (bool, error)
}

// RoleStore covers role definitions and the privilege bundle each carries.
type RoleStore interface {
	FindByID(ctx context.Context, id string) (*models.Role, error)
	FindByName(ctx context.Context, name string) (*models.Role, error)
	List(ctx context.Context) ([]models.Role, error)
	Create(ctx context.Context, tx *sql.Tx, r *models.Role) error
	Update(ctx context.Context, tx *sql.Tx, r *models.Role) error
	Delete(ctx context.Context, tx *sql.Tx, id string) error
	ListPrivileges(ctx context.Context, roleID string) ([]models.PrivilegeKey, error)
	AddPrivilege(ctx context.Context, tx *sql.Tx, roleID string, privilege models.PrivilegeKey) error
	RemovePrivilege(ctx context.Context, tx *sql.Tx, roleID string, privilege models.PrivilegeKey) error
	HasPrivilege(ctx context.Context, tx *sql.Tx, roleID string, privilege models.PrivilegeKey) (bool, error)
	CountRolesGrantingPrivilege(ctx context.Context, tx *sql.Tx, privilege models.PrivilegeKey) (int, error)
}

// UserRoleStore covers role assignments. Revoke is DELETE; history lives in audit_events.
type UserRoleStore interface {
	FindForUpdate(ctx context.Context, tx *sql.Tx, userID, roleID string) (*models.UserRole, error)
	ListByUser(ctx context.Context, userID string) ([]models.UserRole, error)
	ListDetailedByUser(ctx context.Context, userID string) ([]UserRoleDetail, error)
	ListByRole(ctx context.Context, roleID string) ([]models.UserRole, error)
	Create(ctx context.Context, tx *sql.Tx, r *models.UserRole) error
	Delete(ctx context.Context, tx *sql.Tx, userID, roleID string) error
	PrivilegesForUser(ctx context.Context, userID string) ([]models.PrivilegeKey, error)
}

// UserPrivilegeStore defines persistence operations for fine-grained admin
// privileges. Only active grants live in the table; revoke is DELETE. The
// full grant/revoke history is in audit_events.
type UserPrivilegeStore interface {
	// Find returns the active grant for (userID, privilege), or nil.
	Find(ctx context.Context, userID string, privilege models.PrivilegeKey) (*models.UserPrivilege, error)
	// FindForUpdate returns the active grant inside a tx with SELECT FOR
	// UPDATE so the caller can serialize grant / revoke decisions.
	FindForUpdate(ctx context.Context, tx *sql.Tx, userID string, privilege models.PrivilegeKey) (*models.UserPrivilege, error)
	// ListByUser returns every active grant held by the user.
	ListByUser(ctx context.Context, userID string) ([]models.UserPrivilege, error)
	// ListByPrivilege returns every active holder of the given privilege.
	ListByPrivilege(ctx context.Context, privilege models.PrivilegeKey) ([]models.UserPrivilege, error)
	// CountByPrivilege returns the number of active holders inside a tx.
	// Used to enforce the last-meta-holder guard when revoking PrivilegesGrant.
	CountByPrivilege(ctx context.Context, tx *sql.Tx, privilege models.PrivilegeKey) (int, error)
	// Create inserts a new grant inside the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, r *models.UserPrivilege) error
	// Delete removes the grant for (userID, privilege) inside the provided tx.
	Delete(ctx context.Context, tx *sql.Tx, userID string, privilege models.PrivilegeKey) error
}

// UserAgreementStore defines persistence operations for versioned user agreements.
type UserAgreementStore interface {
	// FindByID returns the agreement, or nil if it does not exist.
	FindByID(ctx context.Context, id string) (*models.UserAgreement, error)
	// FindByIDTx is FindByID inside the given transaction.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string) (*models.UserAgreement, error)
	// FindCurrent returns the PUBLISHED version with the newest published_at, or nil when nothing is published.
	FindCurrent(ctx context.Context) (*models.UserAgreement, error)
	// List returns every version, the newest first.
	List(ctx context.Context) ([]models.UserAgreement, error)
	// ListPendingForUser returns the current version if the user has not accepted it, else an empty list.
	ListPendingForUser(ctx context.Context, userID string) ([]models.UserAgreement, error)
	// Create inserts a new agreement inside the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, a *models.UserAgreement) error
	// Update writes every mutable column and bumps updated_at.
	Update(ctx context.Context, tx *sql.Tx, a *models.UserAgreement) error
	// Delete removes the agreement inside the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
	// CountAcceptances returns how many users accepted the agreement.
	CountAcceptances(ctx context.Context, agreementID string) (int, error)
	// CountPendingUsers returns the non-system, pending or active users who have not accepted the agreement.
	CountPendingUsers(ctx context.Context, agreementID string) (int, error)
}

// ServiceAccountStore defines persistence operations for service accounts. Find methods return nil if not found.
type ServiceAccountStore interface {
	FindByID(ctx context.Context, id string) (*models.ServiceAccount, error)
	FindByKey(ctx context.Context, key string) (*models.ServiceAccount, error)
	// FindByIDTx returns the service account locked FOR UPDATE in tx.
	FindByIDTx(ctx context.Context, tx *sql.Tx, id string) (*models.ServiceAccount, error)
	List(ctx context.Context) ([]models.ServiceAccount, error)
	Create(ctx context.Context, tx *sql.Tx, a *models.ServiceAccount) error
	Update(ctx context.Context, tx *sql.Tx, a *models.ServiceAccount) error
}

// UserAgreementAcceptanceStore defines persistence operations for the record of who accepted which agreement.
type UserAgreementAcceptanceStore interface {
	// FindTx returns the user's acceptance of the agreement inside tx, or nil.
	FindTx(ctx context.Context, tx *sql.Tx, userID, agreementID string) (*models.UserAgreementAcceptance, error)
	// Create inserts an acceptance and returns false when the user already accepted that agreement.
	Create(ctx context.Context, tx *sql.Tx, a *models.UserAgreementAcceptance) (bool, error)
	// ListByAgreement returns acceptances newest first.
	ListByAgreement(ctx context.Context, agreementID string, limit, offset int) ([]models.UserAgreementAcceptance, error)
	// ListPendingUsers returns the users counted by CountPendingUsers, ordered by email.
	ListPendingUsers(ctx context.Context, agreementID string, limit, offset int) ([]models.User, error)
	// ListByUserTx returns the user's acceptances inside tx.
	ListByUserTx(ctx context.Context, tx *sql.Tx, userID string) ([]models.UserAgreementAcceptance, error)
	// ReassignUser moves every acceptance of fromUserID over to toUserID.
	ReassignUser(ctx context.Context, tx *sql.Tx, fromUserID, toUserID string) error
	// Delete removes an acceptance by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
}

// ComputeAllocationUsageStore defines persistence operations for the
// append-only log of resource consumption events charged against a compute
// allocation.
type ComputeAllocationUsageStore interface {
	// FindByID returns the usage with the given ID, or nil if it does not exist.
	FindByID(ctx context.Context, id string) (*models.ComputeAllocationUsage, error)
	// FindByAllocation returns the usage events of the allocation's current
	// period, ordered by calculated_time ascending.
	FindByAllocation(ctx context.Context, allocationID string) ([]models.ComputeAllocationUsage, error)
	// FindByUser returns every usage event attributed to the given user,
	// ordered by calculated_time ascending.
	FindByUser(ctx context.Context, userID string) ([]models.ComputeAllocationUsage, error)
	// FindByComputeAllocationIDAndJobID returns the usage event for the given
	// compute allocation ID and job ID, or nil if it does not exist.
	FindByComputeAllocationIDAndJobID(ctx context.Context, allocationID, jobID string) (*models.ComputeAllocationUsage, error)
	// SumSUForAllocation returns the SUs consumed against the allocation
	// between its start and end dates. A renewal moves the dates, so usage
	// from the earlier period stops counting.
	SumSUForAllocation(ctx context.Context, allocationID string) (float64, error)
	// SumSUForUserInAllocation is SumSUForAllocation for one user.
	SumSUForUserInAllocation(ctx context.Context, allocationID, userID string) (float64, error)
	// SumRawForSiblings returns the raw amount used under the project's other allocations on the allocation's cluster,
	// on one resource and by one user; an empty ID covers all.
	SumRawForSiblings(ctx context.Context, allocationID, resourceID, userID string) (float64, error)
	// LatestCalculatedTimeForCluster returns the latest calculated_time of usage
	// recorded against the cluster's allocations, or nil when there is none.
	LatestCalculatedTimeForCluster(ctx context.Context, clusterID string) (*time.Time, error)
	// Create inserts a new usage event within the provided transaction.
	Create(ctx context.Context, tx *sql.Tx, u *models.ComputeAllocationUsage) error
	// Delete removes a usage event by ID within the provided transaction.
	Delete(ctx context.Context, tx *sql.Tx, id string) error
	// DeleteByAllocationAndUser removes the user's usage events on the allocation within the provided transaction.
	DeleteByAllocationAndUser(ctx context.Context, tx *sql.Tx, allocationID, userID string) error
	// ReassignUser moves every usage event of fromUserID over to toUserID.
	ReassignUser(ctx context.Context, tx *sql.Tx, fromUserID, toUserID string) error
	// SumByUserTx returns the user's usage summed per allocation.
	SumByUserTx(ctx context.Context, tx *sql.Tx, userID string) ([]UserAllocationUsage, error)
}

// UserAllocationUsage is a user's usage events on one allocation, counted and summed.
type UserAllocationUsage struct {
	ComputeAllocationID string  `db:"compute_allocation_id"`
	UserID              string  `db:"user_id"`
	Records             int     `db:"records"`
	SU                  float64 `db:"su"`
}

// StorageStore keeps each cluster's storages.
type StorageStore interface {
	// List returns every cluster's storages, pending ones first.
	List(ctx context.Context) ([]models.Storage, error)
	// Lock runs storage writes one at a time, so none acts on a storage another changes between its reads and writes.
	Lock(ctx context.Context, tx *sql.Tx) error
	// AccountHolders returns the scope's provisioned accounts.
	AccountHolders(ctx context.Context, tx *sql.Tx, scope StorageScope) ([]StorageHolder, error)
	// AllocationHolders returns the scope's active allocations with a provisioned group.
	AllocationHolders(ctx context.Context, tx *sql.Tx, scope StorageScope) ([]StorageHolder, error)
	// MemberHolders returns the scope's active memberships whose account and allocation both qualify.
	MemberHolders(ctx context.Context, tx *sql.Tx, scope StorageScope) ([]StorageHolder, error)
	// Users returns every user, or the one with userID, oldest first.
	Users(ctx context.Context, tx *sql.Tx, userID string) ([]models.User, error)
	// ReleaseByUser marks every storage the user holds pending deletion, held by no user.
	ReleaseByUser(ctx context.Context, tx *sql.Tx, userID string) error
	// ReassignUser locks storages and moves the active ones fromUserID holds on the cluster to toUserID, except those of nameTypes.
	ReassignUser(ctx context.Context, tx *sql.Tx, clusterID, fromUserID, toUserID string, nameTypes []models.StorageType) error
	// Retire marks the scope's active storages on the clusters pending deletion, except desired ones and kept types.
	Retire(ctx context.Context, tx *sql.Tx, scope StorageScope, claimedClusterIDs []string, keptTypes []models.StorageType, desired []models.Storage) error
	// Upsert makes or updates and activates each storage at its path, keeping an administrator's live quota and another
	// user's storage. It returns those it made or changed, a parent first.
	Upsert(ctx context.Context, tx *sql.Tx, desired []models.Storage) ([]models.Storage, error)
	// SetQuota replaces the quota of a storage that has one of its own, and returns the storage and its old quota; nil without one.
	SetQuota(ctx context.Context, tx *sql.Tx, id string, bytes int64, until time.Time) (*models.Storage, int64, error)
	// Delete drops a pending storage and those under it once all of them are pending, and returns the storage.
	Delete(ctx context.Context, tx *sql.Tx, id string) (*models.Storage, error)
}

// execOnce runs an update and reports whether it changed exactly one row.
func execOnce(ctx context.Context, tx *sql.Tx, query string, args ...any) (bool, error) {
	res, err := tx.ExecContext(ctx, query, args...)
	if err != nil {
		return false, err
	}
	n, err := res.RowsAffected()
	return n == 1, err
}
