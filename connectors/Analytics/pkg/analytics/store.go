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

package analytics

import (
	"context"
	"database/sql"
	"time"

	"github.com/jmoiron/sqlx"
)

// A usage row counts while its resource's mapping is active, from that mapping's start.
const inAllocationPeriod = `EXISTS (SELECT 1 FROM active_compute_allocation_resource_mappings m
	 WHERE m.compute_allocation_id = u.compute_allocation_id AND m.compute_cluster_resource_id = u.compute_cluster_resource_id
	   AND u.calculated_time >= m.start_time)`

// ProjectRow is a project the caller is involved with plus the
// caller's governance role on it. Role is null when the caller has only
// allocation membership (a plain member).
type ProjectRow struct {
	ProjectID string         `db:"id"`
	Title     string         `db:"title"`
	Role      sql.NullString `db:"role"`
}

// AllocationRow is one allocation with its consumed credits, tagged
// with its project so callers can group across projects in one query.
type AllocationRow struct {
	ProjectID    string     `db:"project_id"`
	ID           string     `db:"id"`
	Name         string     `db:"name"`
	Status       string     `db:"status"`
	SUAmount     int64      `db:"su_amount"`
	UsedSUAmount float64    `db:"used_su_amount"`
	StartTime    *time.Time `db:"start_time"`
	EndTime      *time.Time `db:"end_time"`
}

// DailyRow is credits consumed on one day against one resource.
type DailyRow struct {
	Day        time.Time `db:"day"`
	ResourceID string    `db:"resource_id"`
	Credits    float64   `db:"credits"`
}

// ResourceRow aggregates one resource's consumption across an
// allocation, including the caller's own slice.
type ResourceRow struct {
	ResourceID   string  `db:"id"`
	Name         string  `db:"name"`
	ResourceType string  `db:"resource_type"`
	Used         float64 `db:"used"`
	UsedNative   float64 `db:"used_native"`
	UsedByCaller float64 `db:"used_by_caller"`
}

// MemberRow is one member's consumption against an allocation.
type MemberRow struct {
	UserID string  `db:"user_id"`
	Name   string  `db:"name"`
	Used   float64 `db:"used"`
}

// JobRow is one usage record (a job's charge) against an allocation.
type JobRow struct {
	ID             string    `db:"id"`
	JobID          string    `db:"job_id"`
	CalculatedTime time.Time `db:"calculated_time"`
	UserID         string    `db:"user_id"`
	UserName       string    `db:"user_name"`
	ResourceID     string    `db:"resource_id"`
	ResourceName   string    `db:"resource_name"`
	ResourceType   string    `db:"resource_type"`
	UsedRawAmount  float64   `db:"used_raw_amount"`
	UsedSUAmount   float64   `db:"used_su_amount"`
}

// Store aggregates usage for the analytics endpoints. Every sum counts only
// usage inside the allocation's current period, the same as the core totals.
type Store interface {
	// ProjectsForUser returns the projects the user touches through a governance
	// role or an active allocation membership. Role is null for a plain member.
	ProjectsForUser(ctx context.Context, userID string) ([]ProjectRow, error)
	// AllProjects returns every project with the user's governance role, null when none.
	AllProjects(ctx context.Context, userID string) ([]ProjectRow, error)
	// AllocationsByID returns the given allocations with their consumed credits, oldest first.
	AllocationsByID(ctx context.Context, ids []string) ([]AllocationRow, error)
	// AllAllocations returns every allocation with its consumed credits, oldest first.
	AllAllocations(ctx context.Context) ([]AllocationRow, error)
	// TotalUsed returns the credits consumed against an allocation.
	TotalUsed(ctx context.Context, allocationID string) (float64, error)
	// DailyUsage returns per-day, per-resource credits for one allocation.
	DailyUsage(ctx context.Context, allocationID string) ([]DailyRow, error)
	// ResourceUsage returns per-resource credits (and the caller's slice) for
	// one allocation, over resources that carry usage.
	ResourceUsage(ctx context.Context, allocationID, callerID string) ([]ResourceRow, error)
	// MemberUsage returns per-member credits for one allocation, ranked by
	// consumption. Callers gate this behind a role check.
	MemberUsage(ctx context.Context, allocationID string) ([]MemberRow, error)
	// Jobs returns a page of usage records (newest first) for one allocation
	// and the total count. A non-nil userID restricts to that user's records.
	Jobs(ctx context.Context, allocationID string, userID *string, limit, offset int) ([]JobRow, int, error)
}

type pgStore struct {
	db *sqlx.DB
}

// NewStore returns a PostgreSQL-backed analytics Store.
func NewStore(db *sqlx.DB) Store {
	return &pgStore{db: db}
}

func (s *pgStore) ProjectsForUser(ctx context.Context, userID string) ([]ProjectRow, error) {
	var rows []ProjectRow
	err := s.db.SelectContext(ctx, &rows,
		`SELECT p.id, p.title, r.role
		   FROM projects p
		   LEFT JOIN project_roles r ON r.project_id = p.id AND r.user_id = $1 AND r.compute_allocation_id IS NULL
		  WHERE p.id IN (SELECT project_id FROM project_roles WHERE user_id = $1)
		  ORDER BY p.title`, userID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgStore) AllProjects(ctx context.Context, userID string) ([]ProjectRow, error) {
	var rows []ProjectRow
	err := s.db.SelectContext(ctx, &rows,
		`SELECT p.id, p.title, r.role
		   FROM projects p
		   LEFT JOIN project_roles r ON r.project_id = p.id AND r.user_id = $1 AND r.compute_allocation_id IS NULL
		  ORDER BY p.title`, userID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

const allocationsWithUsage = `SELECT ca.project_id, ca.id, ca.name, ca.status,
		        ca.su_amount, ca.start_time, ca.end_time,
		        COALESCE(SUM(u.used_su_amount), 0) AS used_su_amount
		   FROM compute_allocations_with_period ca
		   LEFT JOIN compute_allocation_usages u
		     ON u.compute_allocation_id = ca.id AND ` + inAllocationPeriod

func (s *pgStore) AllocationsByID(ctx context.Context, ids []string) ([]AllocationRow, error) {
	if len(ids) == 0 {
		return nil, nil
	}
	query, args, err := sqlx.In(allocationsWithUsage+`
		  WHERE ca.id IN (?)
		  GROUP BY ca.project_id, ca.id, ca.name, ca.status, ca.su_amount, ca.start_time, ca.end_time
		  ORDER BY ca.start_time`, ids)
	if err != nil {
		return nil, err
	}
	var rows []AllocationRow
	if err := s.db.SelectContext(ctx, &rows, s.db.Rebind(query), args...); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgStore) AllAllocations(ctx context.Context) ([]AllocationRow, error) {
	var rows []AllocationRow
	if err := s.db.SelectContext(ctx, &rows, allocationsWithUsage+`
		  GROUP BY ca.project_id, ca.id, ca.name, ca.status, ca.su_amount, ca.start_time, ca.end_time
		  ORDER BY ca.start_time`); err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgStore) TotalUsed(ctx context.Context, allocationID string) (float64, error) {
	var total float64
	err := s.db.GetContext(ctx, &total,
		`SELECT COALESCE(SUM(u.used_su_amount), 0)
		   FROM compute_allocation_usages u
		   JOIN compute_allocations ca ON ca.id = u.compute_allocation_id
		  WHERE u.compute_allocation_id = $1 AND `+inAllocationPeriod, allocationID)
	if err != nil {
		return 0, err
	}
	return total, nil
}

func (s *pgStore) DailyUsage(ctx context.Context, allocationID string) ([]DailyRow, error) {
	var rows []DailyRow
	err := s.db.SelectContext(ctx, &rows,
		`SELECT DATE(u.calculated_time) AS day,
		        u.compute_cluster_resource_id AS resource_id,
		        SUM(u.used_su_amount) AS credits
		   FROM compute_allocation_usages u
		   JOIN compute_allocations ca ON ca.id = u.compute_allocation_id
		  WHERE u.compute_allocation_id = $1 AND `+inAllocationPeriod+`
		  GROUP BY day, resource_id
		  ORDER BY day`, allocationID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgStore) ResourceUsage(ctx context.Context, allocationID, callerID string) ([]ResourceRow, error) {
	var rows []ResourceRow
	err := s.db.SelectContext(ctx, &rows,
		`SELECT r.id, r.name, r.resource_type,
		        SUM(u.used_su_amount) AS used,
		        COALESCE(SUM(u.used_raw_amount), 0) AS used_native,
		        SUM(CASE WHEN u.user_id = $1 THEN u.used_su_amount ELSE 0 END) AS used_by_caller
		   FROM compute_allocation_usages u
		   JOIN compute_cluster_resources r
		     ON r.id = u.compute_cluster_resource_id
		   JOIN compute_allocations ca ON ca.id = u.compute_allocation_id
		  WHERE u.compute_allocation_id = $2 AND `+inAllocationPeriod+`
		  GROUP BY r.id, r.name, r.resource_type
		  ORDER BY r.name`, callerID, allocationID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}

func (s *pgStore) Jobs(ctx context.Context, allocationID string, userID *string, limit, offset int) ([]JobRow, int, error) {
	where := "u.compute_allocation_id = ? AND " + inAllocationPeriod
	args := []any{allocationID}
	if userID != nil {
		where += " AND u.user_id = ?"
		args = append(args, *userID)
	}

	var total int
	if err := s.db.GetContext(ctx, &total,
		s.db.Rebind("SELECT COUNT(*) FROM compute_allocation_usages u JOIN compute_allocations ca ON ca.id = u.compute_allocation_id WHERE "+where), args...); err != nil {
		return nil, 0, err
	}

	var rows []JobRow
	err := s.db.SelectContext(ctx, &rows,
		s.db.Rebind(`SELECT u.id, u.job_id, u.calculated_time, u.user_id,
		        TRIM(CONCAT(COALESCE(usr.first_name, ''), ' ', COALESCE(usr.last_name, ''))) AS user_name,
		        u.compute_cluster_resource_id AS resource_id,
		        COALESCE(r.name, '') AS resource_name,
		        COALESCE(r.resource_type, '') AS resource_type,
		        u.used_raw_amount,
		        u.used_su_amount AS used_su_amount
		   FROM compute_allocation_usages u
		   JOIN compute_allocations ca ON ca.id = u.compute_allocation_id
		   LEFT JOIN users usr ON usr.id = u.user_id
		   LEFT JOIN compute_cluster_resources r ON r.id = u.compute_cluster_resource_id
		  WHERE `+where+`
		  ORDER BY u.calculated_time DESC, u.id
		  LIMIT ? OFFSET ?`), append(args, limit, offset)...)
	if err != nil {
		return nil, 0, err
	}
	return rows, total, nil
}

func (s *pgStore) MemberUsage(ctx context.Context, allocationID string) ([]MemberRow, error) {
	var rows []MemberRow
	err := s.db.SelectContext(ctx, &rows,
		`SELECT u.user_id,
		        COALESCE(NULLIF(TRIM(CONCAT(COALESCE(usr.first_name, ''), ' ', COALESCE(usr.last_name, ''))), ''), usr.email) AS name,
		        SUM(u.used_su_amount) AS used
		   FROM compute_allocation_usages u
		   JOIN users usr ON usr.id = u.user_id
		   JOIN compute_allocations ca ON ca.id = u.compute_allocation_id
		  WHERE u.compute_allocation_id = $1 AND `+inAllocationPeriod+`
		  GROUP BY u.user_id, usr.first_name, usr.last_name, usr.email
		  ORDER BY used DESC`, allocationID)
	if err != nil {
		return nil, err
	}
	return rows, nil
}
