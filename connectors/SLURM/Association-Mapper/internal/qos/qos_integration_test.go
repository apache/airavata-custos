//go:build integration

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

package qos

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5/pgconn"

	slurmdb "github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/db"
	"github.com/apache/airavata-custos/internal/db/dbtest"
	"github.com/apache/airavata-custos/internal/tracing/tracingtest"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// Make sure QoS and their grants set, validate and round-trip, and a grant change is published.
func TestQoS_CRUDAndGrants(t *testing.T) {
	ctx := tracingtest.Context()
	database := dbtest.Open(t, dbtest.CoreDSN(t), dbtest.Migrations{FS: slurmdb.MigrationFS(), Dir: "migrations", Name: "slurm"})
	bus, err := events.New(ctx, database)
	if err != nil {
		t.Fatalf("bus: %v", err)
	}
	core := service.New(database, bus)
	svc := NewService(database, bus, core)
	must := func(what string, err error) {
		t.Helper()
		if err != nil {
			t.Fatalf("%s: %v", what, err)
		}
	}
	suffix := uuid.NewString()[:8]
	org, err := core.CreateOrganization(ctx, &models.Organization{Name: "qos-" + suffix})
	must("create organization", err)
	pi, err := core.CreateUser(ctx, &models.User{OrganizationID: org.ID, Email: "qos-" + suffix + "@example.edu", Type: models.UserTypeClusterLocal})
	must("create user", err)
	project, err := core.CreateProject(ctx, &models.Project{Title: "qos-" + suffix, ProjectPIID: pi.ID})
	must("create project", err)
	cluster, err := core.CreateComputeCluster(ctx, &models.ComputeCluster{Name: "qos-" + suffix})
	must("create cluster", err)
	other, err := core.CreateComputeCluster(ctx, &models.ComputeCluster{Name: "qos-other-" + suffix})
	must("create other cluster", err)
	alloc, err := core.CreateComputeAllocation(ctx, &models.ComputeAllocation{ProjectID: project.ID, Name: "qos-" + suffix, ComputeClusterID: cluster.ID,
		InitialSUAmount: 10, StartTime: time.Now().UTC(), EndTime: time.Now().UTC().Add(time.Hour)})
	must("create allocation", err)
	member, err := core.CreateComputeAllocationMembership(ctx, &models.ComputeAllocationMembership{ComputeAllocationID: alloc.ID, UserID: pi.ID})
	must("create membership", err)
	long, short := "long-"+suffix, "short-"+suffix

	gpus, wall := int64(64), int64(120)
	q, err := svc.CreateQoS(ctx, &QoS{ComputeClusterID: cluster.ID, Name: long, Priority: 10, MaxWallMinutesPerJob: &wall,
		ResourceLimits: []ResourceLimit{{ResourceLimit: models.ResourceLimit{ResourceType: "gres/gpu"}, MaxPerUser: &gpus}}})
	must("create qos", err)
	var pgErr *pgconn.PgError
	if _, err := svc.CreateQoS(ctx, &QoS{ComputeClusterID: other.ID, Name: long}); !errors.As(err, &pgErr) || pgErr.Code != "23505" {
		t.Errorf("duplicate name on another cluster: got %v, want unique violation", err)
	}
	if _, err := svc.CreateQoS(ctx, &QoS{ComputeClusterID: cluster.ID, Name: "Bad Name"}); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("bad name: got %v, want ErrInvalidInput", err)
	}
	if _, err := svc.CreateQoS(ctx, &QoS{ComputeClusterID: "missing", Name: short}); !errors.Is(err, service.ErrNotFound) {
		t.Errorf("unknown cluster: got %v, want ErrNotFound", err)
	}
	q.Name, q.Priority, q.ResourceLimits = "renamed", 20, nil
	if got, err := svc.UpdateQoS(ctx, q); err != nil || got.Name != long || len(got.ResourceLimits) != 0 {
		t.Fatalf("update qos keeps name, clears tres limits: got %+v, %v", got, err)
	}

	memberQoS := func() []string {
		t.Helper()
		grants, err := svc.AllocationGrants(ctx, alloc.ID)
		must("get grants", err)
		return grants.Members[member.ID]
	}
	if got := memberQoS(); got != nil {
		t.Errorf("new member qos: got %v, want inherited", got)
	}
	if _, err := svc.SetMembershipQoS(ctx, member.ID, []string{"missing"}); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("undefined member qos: got %v, want ErrInvalidInput", err)
	}
	_, err = svc.SetMembershipQoS(ctx, member.ID, []string{long})
	must("set member qos", err)
	if got := memberQoS(); len(got) != 1 || got[0] != long {
		t.Errorf("member qos: got %v, want %s", got, long)
	}
	if err := svc.DeleteQoS(ctx, cluster.ID, q.ID); !errors.Is(err, service.ErrInUse) {
		t.Errorf("delete granted by a member: got %v, want ErrInUse", err)
	}
	if _, err := svc.SetMembershipQoS(ctx, member.ID, nil); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("inherit while allocation has no qos: got %v, want ErrInvalidInput", err)
	}

	if _, err := svc.SetAllocationQoS(ctx, alloc.ID, []string{"missing"}); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("undefined qos: got %v, want ErrInvalidInput", err)
	}
	if _, err := svc.SetAllocationQoS(ctx, alloc.ID, []string{long, long}); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("repeated qos: got %v, want ErrInvalidInput", err)
	}
	bus.Subscribe("qos-test", AllocationGrantEvent, func(context.Context, events.Event, interface{}) error { return nil })
	_, err = svc.SetAllocationQoS(ctx, alloc.ID, []string{long})
	must("set allocation qos", err)
	var published int
	must("count events", database.Get(&published, `SELECT COUNT(*) FROM events WHERE event_type = $1 AND payload->>'id' = $2`, string(AllocationGrantEvent), alloc.ID))
	if published != 1 {
		t.Errorf("allocation grant events: got %d, want 1", published)
	}
	if got, err := svc.AllocationQoS(ctx, alloc.ID); err != nil || len(got) != 1 || got[0] != long {
		t.Fatalf("allocation qos: got %v, %v", got, err)
	}
	listed, err := svc.ListQoS(ctx, cluster.ID)
	if err != nil || len(listed) != 1 {
		t.Fatalf("cluster qos: got %v, %v", listed, err)
	}
	if r := listed[0]; r.Name != long || r.Priority != 20 || len(r.ResourceLimits) != 0 || *r.MaxWallMinutesPerJob != 120 || r.AllocationCount != 1 {
		t.Errorf("listed qos: got %+v", r)
	}
	if err := svc.DeleteQoS(ctx, cluster.ID, q.ID); !errors.Is(err, service.ErrInUse) {
		t.Errorf("delete granted by an allocation: got %v, want ErrInUse", err)
	}

	_, err = svc.SetMembershipQoS(ctx, member.ID, nil)
	must("inherit allocation qos", err)
	if got := memberQoS(); got != nil {
		t.Errorf("member qos after inherit: got %v, want inherited", got)
	}
	if _, err := svc.SetAllocationQoS(ctx, alloc.ID, nil); !errors.Is(err, service.ErrInvalidInput) {
		t.Errorf("clear allocation qos: got %v, want ErrInvalidInput", err)
	}

	_, err = svc.CreateQoS(ctx, &QoS{ComputeClusterID: cluster.ID, Name: short})
	must("create second qos", err)
	_, err = svc.SetAllocationQoS(ctx, alloc.ID, []string{short})
	must("switch allocation qos", err)
	must("delete qos", svc.DeleteQoS(ctx, cluster.ID, q.ID))

	must("delete allocation", core.DeleteComputeAllocation(ctx, alloc.ID))
	var grants int
	must("count grants", database.Get(&grants, `SELECT COUNT(*) FROM slurm_allocation_qos WHERE compute_allocation_id = $1`, alloc.ID))
	if grants != 0 {
		t.Errorf("grants of a deleted allocation: got %d, want 0", grants)
	}
}
