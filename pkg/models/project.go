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

package models

import "time"

// UserStatus enumerates the lifecycle states a User may occupy.
type UserStatus string

const (
	UserPending   UserStatus = "PENDING"
	UserActive    UserStatus = "ACTIVE"
	UserInactive  UserStatus = "INACTIVE"
	UserSuspended UserStatus = "SUSPENDED"
	UserMerged    UserStatus = "MERGED"
)

// ProjectStatus enumerates the lifecycle states a Project may occupy.
type ProjectStatus string

const (
	ProjectActive   ProjectStatus = "ACTIVE"
	ProjectInactive ProjectStatus = "INACTIVE"
	ProjectDeleted  ProjectStatus = "DELETED"
)

type Project struct {
	ID           string        `json:"id"            db:"id"`
	OriginatedID string        `json:"originated_id" db:"originated_id"` // Unique; names its allocations' scheduler accounts. For example: an ACCESS grant number.
	Title        string        `json:"title"         db:"title"`
	Origination  string        `json:"origination"   db:"origination"` // ACCESS, NAIRR, XRASS, etc.
	ProjectPIID  string        `json:"project_pi_id" db:"project_pi_id"`
	Status       ProjectStatus `json:"status"        db:"status"`
	CreatedTime  time.Time     `json:"created_time"  db:"created_time"`
}

type Organization struct {
	ID           string `json:"id"            db:"id"`
	OriginatedID string `json:"originated_id" db:"originated_id"` // The ID of the organization in origination. For example: ACCESS Record ID.
	Name         string `json:"name"          db:"name"`
}

// UserType enumerates the types of users.
type UserType string

const (
	UserTypeClusterLocal UserType = "CLUSTER_LOCAL"
	UserTypeVirtual      UserType = "VIRTUAL"
	UserTypeSystem       UserType = "SYSTEM"
)

type User struct {
	ID             string     `json:"id"              db:"id"`
	OrganizationID string     `json:"organization_id" db:"organization_id"`
	FirstName      string     `json:"first_name"      db:"first_name"`
	LastName       string     `json:"last_name"       db:"last_name"`
	MiddleName     string     `json:"middle_name,omitempty" db:"middle_name"`
	Email          string     `json:"email"           db:"email"`
	Status         UserStatus `json:"status"          db:"status"`
	Type           UserType   `json:"type"            db:"type"`
	CreatedAt      time.Time  `json:"created_at"      db:"created_at"`
}

// UserMergeItemKind is a kind of item a user holds that a merge keeps or drops.
type UserMergeItemKind string

const (
	UserMergeUserIdentity                UserMergeItemKind = "user_identity"
	UserMergeComputeClusterUser          UserMergeItemKind = "compute_cluster_user"
	UserMergeComputeAllocationMembership UserMergeItemKind = "compute_allocation_membership"
	UserMergeProjectRole                 UserMergeItemKind = "project_role"
	UserMergePrivilege                   UserMergeItemKind = "privilege"
	UserMergeRole                        UserMergeItemKind = "role"
	UserMergeAgreementAcceptance         UserMergeItemKind = "agreement_acceptance"
	UserMergeComputeAllocationUsage      UserMergeItemKind = "compute_allocation_usage"
)

// UserMergeOption is one item of either user, named in a merge by its ID as
// kept or dropped. The options of one choice are the items of which the merged
// user keeps one: the accounts on one cluster, the memberships of one
// allocation, the roles on one project. A lone option is kept or dropped,
// except an allocation membership, which is kept.
type UserMergeOption struct {
	ID     string            `json:"id"`
	Kind   UserMergeItemKind `json:"kind"`
	Label  string            `json:"label"`
	Detail string            `json:"detail"`
	// The user who holds it.
	UserID string `json:"user_id"`
}

// UserMerge is one admin-confirmed merge of the retiring user into the surviving user.
type UserMerge struct {
	SurvivingUserID string `json:"surviving_user_id"`
	RetiringUserID  string `json:"retiring_user_id"`
	// The retiring user's cluster accounts and the survivor's dropped ones.
	ComputeClusterUserIDs []string `json:"compute_cluster_user_ids"`
}
