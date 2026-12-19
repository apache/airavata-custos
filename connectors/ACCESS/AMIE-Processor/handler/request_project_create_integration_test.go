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

package handler

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/apache/airavata-custos/connectors/ACCESS/AMIE-Processor/model"
	"github.com/apache/airavata-custos/internal/tracing/tracingtest"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/jmoiron/sqlx"
)

// baseRPCBody returns a fully populated request_project_create body with
// every required field present.
func baseRPCBody() map[string]any {
	return map[string]any{
		"AllocationType":        "new",
		"EndDate":               "2097-01-01",
		"GrantNumber":           "TG-BL-001",
		"ProjectTitle":          "Baseline project",
		"PfosNumber":            "PFOS-1",
		"PiFirstName":           "Pat",
		"PiLastName":            "First",
		"PiOrganization":        "Baseline Org",
		"PiOrgCode":             "BASELINE",
		"StartDate":             "2026-01-01",
		"ResourceList":          []any{"compute.access-ci.org"},
		"RecordID":              "rec-bl-001",
		"ServiceUnitsAllocated": "1000",
		"PiGlobalID":            "bl-pi-001",
		"PiEmail":               "pat.first@baseline.example.edu",
	}
}

// TestRequestProjectCreate_HappyPath asserts the spec-required side effects
// of a first-delivery request_project_create with a complete body. The
// handler MUST:
//   - persist the PI as a local Person with a site-assigned PersonID
//   - persist a local Project with a site-assigned ProjectID, identified
//     long-term by GrantNumber
//   - persist an initial Allocation for the project carrying
//     ServiceUnitsAllocated / StartDate / EndDate
//   - reply notify_project_create with PiPersonID, PiRemoteSiteLogin, ProjectID
func TestRequestProjectCreate_HappyPath(t *testing.T) {
	database := setupTestDB(t)

	body := baseRPCBody()
	pkt := insertPacket(t, database, "request_project_create", body)

	svc := newTestCoreService(database)
	audit := newTestAuditService(database)
	amie := &fakeAmieClient{}
	h := NewRequestProjectCreateHandler(svc, testClusterID, amie, audit, nil)

	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	}); err != nil {
		t.Fatalf("Handle returned error: %v", err)
	}

	if got := countRows(t, database, "organizations"); got != 1 {
		t.Errorf("organizations: got %d, want 1", got)
	}
	if got := countRows(t, database, "users"); got != 1 {
		t.Errorf("users: got %d, want 1", got)
	}
	if got := countRows(t, database, "user_identities"); got != 1 {
		t.Errorf("user_identities: got %d, want 1", got)
	}
	if got := countRows(t, database, "projects"); got != 1 {
		t.Errorf("projects: got %d, want 1", got)
	}

	var title string
	if err := database.Get(&title, "SELECT title FROM projects LIMIT 1"); err != nil || title != "Baseline project" {
		t.Errorf("project title: got %q, %v; want %q", title, err, "Baseline project")
	}
	if got := countRows(t, database, "compute_allocations"); got != 1 {
		t.Errorf("compute_allocations: got %d, want 1", got)
	}
	// Unregistered packet resources create no mapping and do not fail the packet.
	if got := countRows(t, database, "compute_allocation_resource_mappings"); got != 0 {
		t.Errorf("compute_allocation_resource_mappings: got %d, want 0 (resource not in catalog)", got)
	}

	var org struct {
		OriginatedID string `db:"originated_id"`
		Name         string `db:"name"`
	}
	if err := database.Get(&org, "SELECT originated_id, name FROM organizations LIMIT 1"); err != nil {
		t.Fatalf("read organization: %v", err)
	}
	if org.OriginatedID != "BASELINE" {
		t.Errorf("organization.originated_id: got %q, want %q", org.OriginatedID, "BASELINE")
	}
	if org.Name != "Baseline Org" {
		t.Errorf("organization.name: got %q, want %q", org.Name, "Baseline Org")
	}

	var user struct {
		ID        string `db:"id"`
		FirstName string `db:"first_name"`
		LastName  string `db:"last_name"`
		Email     string `db:"email"`
		Status    string `db:"status"`
	}
	if err := database.Get(&user, "SELECT id, first_name, last_name, email, status FROM users LIMIT 1"); err != nil {
		t.Fatalf("read user: %v", err)
	}
	if user.FirstName != "Pat" || user.LastName != "First" {
		t.Errorf("user name: got %q %q, want Pat First", user.FirstName, user.LastName)
	}
	if user.Email != "pat.first@baseline.example.edu" {
		t.Errorf("user.email: got %q", user.Email)
	}
	if user.Status != "PENDING" {
		t.Errorf("user.status: got %q, want PENDING", user.Status)
	}

	var ident struct {
		Source     string  `db:"source"`
		ExternalID string  `db:"external_id"`
		Email      *string `db:"email"`
		UserID     string  `db:"user_id"`
	}
	if err := database.Get(&ident, "SELECT source, external_id, email, user_id FROM user_identities LIMIT 1"); err != nil {
		t.Fatalf("read user_identity: %v", err)
	}
	if ident.Source != "access" {
		t.Errorf("identity.source: got %q, want access", ident.Source)
	}
	if ident.ExternalID != "bl-pi-001" {
		t.Errorf("identity.external_id: got %q", ident.ExternalID)
	}
	if ident.UserID != user.ID {
		t.Errorf("identity.user_id: got %q, want %q", ident.UserID, user.ID)
	}

	var proj struct {
		ID           string `db:"id"`
		OriginatedID string `db:"originated_id"`
		ProjectPIID  string `db:"project_pi_id"`
		Status       string `db:"status"`
	}
	if err := database.Get(&proj, "SELECT id, originated_id, project_pi_id, status FROM projects LIMIT 1"); err != nil {
		t.Fatalf("read project: %v", err)
	}
	if proj.OriginatedID != "TG-BL-001" {
		t.Errorf("project.originated_id: got %q, want TG-BL-001", proj.OriginatedID)
	}
	if proj.ProjectPIID != user.ID {
		t.Errorf("project.project_pi_id: got %q, want %q", proj.ProjectPIID, user.ID)
	}
	if proj.Status != "ACTIVE" {
		t.Errorf("project.status: got %q, want ACTIVE", proj.Status)
	}

	var alloc struct {
		ProjectID        string  `db:"project_id"`
		SUAmount         float64 `db:"su_amount"`
		ComputeClusterID string  `db:"compute_cluster_id"`
	}
	if err := database.Get(&alloc,
		"SELECT project_id, su_amount, compute_cluster_id FROM compute_allocations LIMIT 1",
	); err != nil {
		t.Fatalf("read allocation: %v", err)
	}
	if alloc.ProjectID != proj.ID {
		t.Errorf("allocation.project_id: got %q, want %q", alloc.ProjectID, proj.ID)
	}
	if alloc.SUAmount != 1000 {
		t.Errorf("allocation.su_amount: got %g, want 1000", alloc.SUAmount)
	}
	if alloc.ComputeClusterID != testClusterID {
		t.Errorf("allocation.compute_cluster_id: got %q, want %q", alloc.ComputeClusterID, testClusterID)
	}

	for _, action := range []model.AuditAction{
		model.AuditCreatePerson,
		model.AuditCreateAccount,
		model.AuditCreateProject,
		model.AuditCreateAllocation,
		model.AuditReplySent,
	} {
		if got := countAuditActions(t, database, pkt.ID, action); got != 1 {
			t.Errorf("audit %s: got %d, want 1", action, got)
		}
	}

	var piCU struct {
		LocalUsername string `db:"local_username"`
	}
	if err := database.Get(&piCU,
		"SELECT local_username FROM compute_cluster_users WHERE user_id = $1 AND compute_cluster_id = $2",
		user.ID, testClusterID,
	); err != nil {
		t.Fatalf("read PI compute_cluster_user: %v", err)
	}
	if piCU.LocalUsername == "" {
		t.Errorf("PI compute_cluster_user.local_username: empty")
	}

	if got, want := amie.lastReplyType(), "notify_project_create"; got != want {
		t.Fatalf("reply type: got %q, want %q", got, want)
	}
	reply := amie.lastReplyBody()
	if reply == nil {
		t.Fatal("reply body missing")
	}
	if got, _ := reply["ProjectID"].(string); got != proj.ID {
		t.Errorf("reply.ProjectID: got %q, want %q", got, proj.ID)
	}
	if got, _ := reply["PiPersonID"].(string); got != user.ID {
		t.Errorf("reply.PiPersonID: got %q, want %q", got, user.ID)
	}
	if got, _ := reply["PiRemoteSiteLogin"].(string); got == "" {
		t.Errorf("reply.PiRemoteSiteLogin: empty; required value")
	} else if got != piCU.LocalUsername {
		t.Errorf("reply.PiRemoteSiteLogin: got %q, want %q", got, piCU.LocalUsername)
	}
}

// Make sure a supplement for a known grant adds its SUs to the existing
// allocation and records a history row, without a second project or allocation.
func TestRequestProjectCreate_SupplementIsIdempotent(t *testing.T) {
	database := setupTestDB(t)

	first := baseRPCBody()
	firstPkt := insertPacket(t, database, "request_project_create", first)

	svc := newTestCoreService(database)
	audit := newTestAuditService(database)
	amie := &fakeAmieClient{}
	h := NewRequestProjectCreateHandler(svc, testClusterID, amie, audit, nil)

	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": firstPkt.Type, "body": first}, firstPkt, "")
	}); err != nil {
		t.Fatalf("first Handle: %v", err)
	}

	second := baseRPCBody()
	second["AllocationType"] = "supplement"
	second["RecordID"] = "rec-bl-001-supp"
	second["ServiceUnitsAllocated"] = "500"
	secondPkt := insertPacket(t, database, "request_project_create", second)

	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": secondPkt.Type, "body": second}, secondPkt, "")
	}); err != nil {
		t.Fatalf("second Handle: %v", err)
	}

	if got := countRows(t, database, "projects"); got != 1 {
		t.Errorf("projects after supplement: got %d, want 1 (no second project)", got)
	}
	if got := countRows(t, database, "compute_allocations"); got != 1 {
		t.Errorf("compute_allocations after supplement: got %d, want 1 (no second base allocation)", got)
	}
	if got := countRows(t, database, "compute_allocation_diffs"); got != 1 {
		t.Errorf("compute_allocation_diffs: got %d, want 1 (supplement records a diff)", got)
	}

	var diff struct {
		DiffType    string  `db:"diff_type"`
		NewSUAmount float64 `db:"new_su_amount"`
	}
	if err := database.Get(&diff,
		"SELECT diff_type, new_su_amount FROM compute_allocation_diffs LIMIT 1",
	); err != nil {
		t.Fatalf("read diff: %v", err)
	}
	if diff.DiffType != "SUPPLEMENT" {
		t.Errorf("diff.diff_type: got %q, want SUPPLEMENT", diff.DiffType)
	}
	if diff.NewSUAmount != 500 {
		t.Errorf("diff.new_su_amount: got %g, want 500 (this packet's delta only, not cumulative)", diff.NewSUAmount)
	}
	if got := allocationAfter(t, database); got.SUAmount != 1500 {
		t.Errorf("su_amount: got %g, want 1500", got.SUAmount)
	}
}

// deliverTwice runs the base project packet, then a second one for the same grant with the given fields changed.
func deliverTwice(t *testing.T, changes map[string]any) *sqlx.DB {
	t.Helper()
	database := setupTestDB(t)
	deliverRPC(t, database, nil)
	deliverRPC(t, database, changes)
	return database
}

// deliverRPC runs one project packet, the base one with the given fields changed.
func deliverRPC(t *testing.T, database *sqlx.DB, changes map[string]any) {
	t.Helper()
	h := NewRequestProjectCreateHandler(newTestCoreService(database), testClusterID, &fakeAmieClient{}, newTestAuditService(database), nil)
	body := baseRPCBody()
	maps.Copy(body, changes)
	pkt := insertPacket(t, database, "request_project_create", body)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	}); err != nil {
		t.Fatalf("Handle: %v", err)
	}
}

// allocationLines returns one line per allocation with its project's originated_id, SUs, and dates, ordered by start date.
// For example, "TG-BL-001 1000 2026-01-01..2027-01-01".
func allocationLines(t *testing.T, database *sqlx.DB) []string {
	t.Helper()
	var allocations []models.ComputeAllocation
	if err := database.Select(&allocations,
		"SELECT (SELECT originated_id FROM projects p WHERE p.id = project_id) AS name, su_amount, start_time, end_time FROM compute_allocations ORDER BY start_time",
	); err != nil {
		t.Fatalf("read allocations: %v", err)
	}
	var lines []string
	for _, a := range allocations {
		lines = append(lines, fmt.Sprintf("%s %g %s..%s", a.Name, a.SUAmount, a.StartTime.UTC().Format(time.DateOnly), a.EndTime.UTC().Format(time.DateOnly)))
	}
	return lines
}

func allocationAfter(t *testing.T, database *sqlx.DB) models.ComputeAllocation {
	t.Helper()
	var a models.ComputeAllocation
	if err := database.Get(&a,
		"SELECT id, su_amount, start_time, end_time FROM compute_allocations LIMIT 1",
	); err != nil {
		t.Fatalf("read allocation: %v", err)
	}
	return a
}

// renewal is the base grant's next period, one year after the first.
var renewal = map[string]any{
	"AllocationType":        "renewal",
	"RecordID":              "rec-bl-001-renew",
	"ServiceUnitsAllocated": "2000",
	"StartDate":             "2097-01-01",
	"EndDate":               "2098-01-01",
}

// Make sure a renewal creates a new allocation in the grant's project, and the earlier allocation keeps its SUs and dates.
func TestRequestProjectCreate_RenewalCreatesNewAllocation(t *testing.T) {
	database := deliverTwice(t, renewal)

	want := []string{"TG-BL-001 1000 2026-01-01..2097-01-01", "TG-BL-001 2000 2097-01-01..2098-01-01"}
	if got := allocationLines(t, database); !slices.Equal(got, want) {
		t.Errorf("allocations: got %v, want %v", got, want)
	}
}

// Make sure a renewal's packet for a second resource adds its SUs to the renewal and creates no third allocation, also
// once an admin moved the renewal's start.
func TestRequestProjectCreate_RenewalSecondResourceAddsSUs(t *testing.T) {
	database := deliverTwice(t, renewal)
	second := maps.Clone(renewal)
	second["RecordID"] = "rec-bl-001-renew-gpu"
	second["ServiceUnitsAllocated"] = "500"
	deliverRPC(t, database, second)
	database.MustExec(`UPDATE compute_allocations SET start_time = '2097-01-02Z' WHERE su_amount = 2500`)
	second["RecordID"] = "rec-bl-001-renew-storage"
	deliverRPC(t, database, second)

	want := []string{"TG-BL-001 1000 2026-01-01..2097-01-01", "TG-BL-001 3000 2097-01-02..2098-01-01"}
	if got := allocationLines(t, database); !slices.Equal(got, want) {
		t.Errorf("allocations: got %v, want %v", got, want)
	}
}

// Make sure a renewal gets the earlier allocation's members, each with the status it had.
func TestRequestProjectCreate_RenewalCarriesMembers(t *testing.T) {
	database := setupTestDB(t)
	deliverRAC(t, database, seedProjectForRAC(t, database))
	if _, err := database.Exec(
		"UPDATE compute_allocation_memberships SET membership_status = 'INACTIVE' WHERE user_id = (SELECT id FROM users WHERE email = $1)", baseRACBody()["UserEmail"]); err != nil {
		t.Fatalf("inactivate membership: %v", err)
	}
	deliverRPC(t, database, renewal)

	var got []string
	if err := database.Select(&got,
		`SELECT u.email || ' ' || m.membership_status
		   FROM compute_allocation_memberships m
		   JOIN users u ON u.id = m.user_id
		   JOIN compute_allocations a ON a.id = m.compute_allocation_id
		  WHERE a.start_time = '2097-01-01'
		  ORDER BY u.email`,
	); err != nil {
		t.Fatalf("read memberships: %v", err)
	}
	want := []string{"pat.first@baseline.example.edu ACTIVE", "sam.userman@user.example.edu INACTIVE"}
	if !slices.Equal(got, want) {
		t.Errorf("renewal members: got %v, want %v", got, want)
	}
}

// Make sure an extension moves only the end date, for the members too, and leaves the SUs alone.
func TestRequestProjectCreate_ExtensionMovesEndDate(t *testing.T) {
	database := deliverTwice(t, map[string]any{
		"AllocationType":        "extension",
		"RecordID":              "rec-bl-001-ext",
		"ServiceUnitsAllocated": "0",
		"EndDate":               "2097-06-01",
	})

	got := allocationAfter(t, database)
	if got.SUAmount != 1000 {
		t.Errorf("su_amount: got %g, want 1000", got.SUAmount)
	}
	if got.EndTime.UTC().Format("2006-01-02") != "2097-06-01" {
		t.Errorf("end date: got %s, want 2097-06-01", got.EndTime)
	}
	var members []time.Time
	if err := database.Select(&members, "SELECT end_time FROM compute_allocation_memberships"); err != nil || len(members) == 0 {
		t.Fatalf("read memberships: %v, %v", members, err)
	}
	for _, end := range members {
		if !end.Equal(got.EndTime) {
			t.Errorf("member's end date: got %s, want %s", end, got.EndTime)
		}
	}
}

// Make sure a project packet for an inactivated project sets the project, its
// allocation and the PI's membership back to active, adding its SUs to that one and not to the renewal it leaves waiting.
func TestRequestProjectCreate_ReactivatesInactiveProject(t *testing.T) {
	database := setupTestDB(t)
	seedProjectForRAC(t, database)
	for _, q := range []string{
		`INSERT INTO compute_allocations (id, project_id, status, compute_cluster_id, su_amount, start_time, end_time)
			SELECT 'renewal', project_id, 'WAITING', compute_cluster_id, 1, start_time + INTERVAL '1 day', end_time + INTERVAL '1 year' FROM compute_allocations`,
		"UPDATE projects SET status = 'INACTIVE'",
		"UPDATE compute_allocations SET status = 'INACTIVE'",
		"UPDATE compute_allocation_memberships SET membership_status = 'INACTIVE'",
	} {
		if _, err := database.Exec(q); err != nil {
			t.Fatalf("%s: %v", q, err)
		}
	}

	svc := newTestCoreService(database)
	h := NewRequestProjectCreateHandler(svc, testClusterID, &fakeAmieClient{}, newTestAuditService(database), nil)
	body := baseRPCBody()
	pkt := insertPacket(t, database, "request_project_create", body)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	}); err != nil {
		t.Fatalf("Handle: %v", err)
	}

	var renewed string
	if err := database.Get(&renewed, `SELECT status || ' ' || su_amount::int FROM compute_allocations WHERE id = 'renewal'`); err != nil || renewed != "WAITING 1" {
		t.Errorf("renewal: got %q (%v), want WAITING 1", renewed, err)
	}
	var statuses []string
	if err := database.Select(&statuses,
		`SELECT status FROM projects
		 UNION ALL SELECT status FROM compute_allocations WHERE id <> 'renewal'
		 UNION ALL SELECT membership_status FROM compute_allocation_memberships`); err != nil {
		t.Fatalf("read statuses: %v", err)
	}
	for _, s := range statuses {
		if s != "ACTIVE" {
			t.Errorf("statuses: got %v, want all ACTIVE", statuses)
			break
		}
	}
}

// Make sure a negative transfer deducts its exact amount, fraction included, from the existing allocation.
func TestRequestProjectCreate_NegativeTransferDeducts(t *testing.T) {
	database := deliverTwice(t, map[string]any{
		"AllocationType":        "transfer",
		"RecordID":              "rec-bl-001-out",
		"ServiceUnitsAllocated": "-300.5",
	})

	if got := allocationAfter(t, database); got.SUAmount != 699.5 {
		t.Errorf("su_amount: got %g, want 699.5", got.SUAmount)
	}
}

// Make sure a project create links a PI who already exists with the same email,
// taking the ACCESS organization and name rather than failing with the duplicate entry error.
func TestRequestProjectCreate_LinksExistingPIByEmail(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestCoreService(database)
	ctx := tracingtest.Context()
	body := baseRPCBody()
	org, err := svc.CreateOrganization(ctx, &models.Organization{Name: "Placeholder Org"})
	if err != nil {
		t.Fatalf("create org: %v", err)
	}
	existing, err := svc.CreateUser(ctx, &models.User{OrganizationID: org.ID, FirstName: "Patty", Email: body["PiEmail"].(string), Status: models.UserActive})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}

	pkt := insertPacket(t, database, "request_project_create", body)
	h := NewRequestProjectCreateHandler(svc, testClusterID, &fakeAmieClient{}, newTestAuditService(database), nil)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	}); err != nil {
		t.Fatalf("Handle returned error: %v", err)
	}

	linked, err := svc.GetUserByUserIdentity(ctx, "access", "bl-pi-001")
	if err != nil || linked.ID != existing.ID {
		t.Fatalf("access identity: got %+v, %v, want it on user %s", linked, err, existing.ID)
	}
	if linked.FirstName != "Pat" || linked.LastName != "First" || linked.OrganizationID == org.ID {
		t.Errorf("user: got %+v, want the ACCESS name and organization", linked)
	}
}

// Make sure a project packet whose PI has no email is rejected as invalid and creates nothing.
func TestRequestProjectCreate_MissingPIEmailIsInvalid(t *testing.T) {
	database := setupTestDB(t)
	body := baseRPCBody()
	delete(body, "PiEmail")
	pkt := insertPacket(t, database, "request_project_create", body)
	h := NewRequestProjectCreateHandler(newTestCoreService(database), testClusterID, &fakeAmieClient{}, newTestAuditService(database), nil)

	err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	})
	if !errors.Is(err, model.ErrInvalidPacket) {
		t.Fatalf("error: got %v, want an invalid packet error", err)
	}
	if got := countRows(t, database, "organizations"); got != 0 {
		t.Errorf("organizations: got %d, want 0", got)
	}
}

// Make sure a grant never lands on a project from elsewhere, even when their names differ only by case.
func TestRequestProjectCreate_RefusesAnotherOriginsProject(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestCoreService(database)
	body := baseRPCBody()
	database.MustExec(`INSERT INTO organizations (id, originated_id, name) VALUES ('o', 'o', 'o')`)
	database.MustExec(`INSERT INTO users (id, organization_id, first_name, last_name, email, status) VALUES ('u', 'o', 'A', 'B', 'u@example.edu', 'ACTIVE')`)
	if _, err := svc.CreateProject(context.Background(), &models.Project{OriginatedID: strings.ToLower(body["GrantNumber"].(string)), Title: "p", Origination: "internal", ProjectPIID: "u"}); err != nil {
		t.Fatalf("create project: %v", err)
	}
	pkt := insertPacket(t, database, "request_project_create", body)
	h := NewRequestProjectCreateHandler(svc, testClusterID, &fakeAmieClient{}, newTestAuditService(database), nil)

	err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	})
	if !errors.Is(err, model.ErrInvalidPacket) || countRows(t, database, "users") != 1 || countRows(t, database, "compute_allocations") != 0 {
		t.Fatalf("got %v, want an invalid packet that creates nothing", err)
	}
}

// TestRequestProjectCreate_MissingGrantNumber asserts the handler rejects a
// packet missing a the protocol-required field, without mutating the DB.
func TestRequestProjectCreate_MissingGrantNumber(t *testing.T) {
	database := setupTestDB(t)

	body := baseRPCBody()
	delete(body, "GrantNumber")
	pkt := insertPacket(t, database, "request_project_create", body)

	svc := newTestCoreService(database)
	audit := newTestAuditService(database)
	amie := &fakeAmieClient{}
	h := NewRequestProjectCreateHandler(svc, testClusterID, amie, audit, nil)

	err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	})
	if err == nil {
		t.Fatal("expected error for missing GrantNumber, got nil")
	}
	if !strings.Contains(err.Error(), "GrantNumber") {
		t.Errorf("error should mention GrantNumber, got: %v", err)
	}
	if got := countRows(t, database, "projects"); got != 0 {
		t.Errorf("projects on validation failure: got %d, want 0", got)
	}
	if got := countRows(t, database, "users"); got != 0 {
		t.Errorf("users on validation failure: got %d, want 0", got)
	}
	if len(amie.Replies) != 0 {
		t.Errorf("amie replies on validation failure: got %d, want 0", len(amie.Replies))
	}
}

// TestRequestProjectCreate_ReplyFailurePropagates asserts the handler
// surfaces a ReplyToPacket failure to the caller so the processor can decide
// to retry. The protocol does not explicitly mandate atomicity on reply
// failure, so this test does not check rollback shape. (Design gap: core
// service writes commit in their own txns, only audit + reply share the
// handler's tx, tracked separately.)
func TestRequestProjectCreate_ReplyFailurePropagates(t *testing.T) {
	database := setupTestDB(t)

	body := baseRPCBody()
	pkt := insertPacket(t, database, "request_project_create", body)

	svc := newTestCoreService(database)
	audit := newTestAuditService(database)
	amie := &fakeAmieClient{FailWith: errors.New("simulated AMIE outage")}
	h := NewRequestProjectCreateHandler(svc, testClusterID, amie, audit, nil)

	err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	})
	if err == nil {
		t.Fatal("expected error when reply fails, got nil")
	}
	if !strings.Contains(err.Error(), "reply") && !strings.Contains(err.Error(), "AMIE") {
		t.Errorf("error should reference reply path, got: %v", err)
	}
	// REPLY_SENT audit row must NOT exist when the reply failed.
	if got := countAuditActions(t, database, pkt.ID, model.AuditReplySent); got != 0 {
		t.Errorf("audit REPLY_SENT on failed reply: got %d, want 0", got)
	}
}

// TestRequestProjectCreate_AttachesRegisteredResources asserts a catalog-registered
// packet resource is mapped with the packet's SUs and not duplicated on re-delivery.
func TestRequestProjectCreate_AttachesRegisteredResources(t *testing.T) {
	database := setupTestDB(t)

	svc := newTestCoreService(database)
	audit := newTestAuditService(database)
	amie := &fakeAmieClient{}
	h := NewRequestProjectCreateHandler(svc, testClusterID, amie, audit, nil)

	resource, err := svc.CreateComputeClusterResource(context.Background(), &models.ComputeClusterResource{
		Name:             "compute.access-ci.org",
		ResourceType:     "slurm",
		ComputeClusterID: testClusterID,
	})
	if err != nil {
		t.Fatalf("seed catalog resource: %v", err)
	}

	body := baseRPCBody()
	pkt := insertPacket(t, database, "request_project_create", body)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	}); err != nil {
		t.Fatalf("Handle returned error: %v", err)
	}

	var mapping struct {
		ComputeClusterResourceID string `db:"compute_cluster_resource_id"`
		SUAmount                 int64  `db:"su_amount"`
	}
	if err := database.Get(&mapping,
		"SELECT compute_cluster_resource_id, su_amount FROM compute_allocation_resource_mappings LIMIT 1",
	); err != nil {
		t.Fatalf("read mapping: %v", err)
	}
	if mapping.ComputeClusterResourceID != resource.ID {
		t.Errorf("mapping.resource_id: got %q, want %q", mapping.ComputeClusterResourceID, resource.ID)
	}
	// The mapping caps the resource at the packet's SUs.
	if mapping.SUAmount != 1000 {
		t.Errorf("mapping cap: got %d, want 1000", mapping.SUAmount)
	}
	if got := countAuditActions(t, database, pkt.ID, model.AuditAttachResource); got != 1 {
		t.Errorf("audit ATTACH_RESOURCE: got %d, want 1", got)
	}

	// Re-delivery (supplement) must not duplicate the mapping.
	second := baseRPCBody()
	second["AllocationType"] = "supplement"
	secondPkt := insertPacket(t, database, "request_project_create", second)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": secondPkt.Type, "body": second}, secondPkt, "")
	}); err != nil {
		t.Fatalf("second Handle: %v", err)
	}
	if got := countRows(t, database, "compute_allocation_resource_mappings"); got != 1 {
		t.Errorf("mappings after re-delivery: got %d, want 1", got)
	}
	if got := countAuditActions(t, database, secondPkt.ID, model.AuditAttachResource); got != 0 {
		t.Errorf("audit ATTACH_RESOURCE on re-delivery: got %d, want 0", got)
	}
}

// Make sure an alias with two catalog resources attaches neither, so the allocation's members share its pool.
func TestRequestProjectCreate_AttachesNoAliasedResource(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestCoreService(database)
	h := NewRequestProjectCreateHandler(svc, testClusterID, &fakeAmieClient{}, newTestAuditService(database), map[string][]string{
		"compute.access-ci.org": {"gpu-b200", "gpu-rtxpro"},
	})
	for _, name := range []string{"gpu-b200", "gpu-rtxpro"} {
		if _, err := svc.CreateComputeClusterResource(context.Background(), &models.ComputeClusterResource{
			Name: name, ResourceType: "slurm", ComputeClusterID: testClusterID,
		}); err != nil {
			t.Fatalf("seed catalog resource %s: %v", name, err)
		}
	}

	body := baseRPCBody()
	pkt := insertPacket(t, database, "request_project_create", body)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
	}); err != nil {
		t.Fatalf("Handle returned error: %v", err)
	}

	var attached []string
	if err := database.Select(&attached,
		`SELECT r.name FROM compute_allocation_resource_mappings m
		 JOIN compute_cluster_resources r ON r.id = m.compute_cluster_resource_id ORDER BY r.name`); err != nil {
		t.Fatalf("read mappings: %v", err)
	}
	if len(attached) != 0 {
		t.Errorf("attached resources: got %v, want none", attached)
	}

	var projectID string
	if err := database.Get(&projectID, "SELECT id FROM projects LIMIT 1"); err != nil {
		t.Fatalf("read project id: %v", err)
	}
	member := baseRACBody()
	member["ProjectID"] = projectID
	accounts := NewRequestAccountCreateHandler(svc, testClusterID, &fakeAmieClient{}, newTestAuditService(database), h.resourceAliases)
	// A later packet for one resource leaves the member on the pool.
	for _, resource := range []string{"compute.access-ci.org", "gpu-b200"} {
		member["ResourceList"] = []any{resource}
		memberPkt := insertPacket(t, database, "request_account_create", member)
		if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
			return accounts.Handle(ctx, tx, map[string]any{"type": memberPkt.Type, "body": member}, memberPkt, "")
		}); err != nil {
			t.Fatalf("request_account_create: %v", err)
		}
	}
	if got := countRows(t, database, "compute_allocation_membership_resource_quotas"); got != 0 {
		t.Errorf("quotas: got %d, want none, so the member draws on the pool", got)
	}
}

// Make sure each packet resource's mapping holds its packets' SUs, moved by their allocation types, the allocation
// their sum, and the PI and each member join only the resources they were added on.
func TestRequestProjectCreate_MapsEachResourceItsSUs(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestCoreService(database)
	for _, name := range []string{"cpu.access-ci.org", "gpu.access-ci.org"} {
		if _, err := svc.CreateComputeClusterResource(context.Background(), &models.ComputeClusterResource{
			Name: name, ResourceType: "slurm", ComputeClusterID: testClusterID,
		}); err != nil {
			t.Fatalf("seed catalog resource %s: %v", name, err)
		}
	}

	for _, step := range []struct {
		resource, allocationType, sus string
		total                         float64
		mappings                      string
		uncapped                      bool // The resource's mapping predates per-resource SUs, so it has none.
	}{
		{"cpu.access-ci.org", "new", "1000", 1000, "cpu.access-ci.org=1000", false},
		{"gpu.access-ci.org", "supplement", "0", 1000, "cpu.access-ci.org=1000", false},
		{"gpu.access-ci.org", "new", "500", 1500, "cpu.access-ci.org=1000,gpu.access-ci.org=500", false},
		{"cpu.access-ci.org", "supplement", "200", 1700, "cpu.access-ci.org=1200,gpu.access-ci.org=500", false},
		{"gpu.access-ci.org", "transfer", "-100", 1600, "cpu.access-ci.org=1200,gpu.access-ci.org=400", false},
		{"cpu.access-ci.org", "transfer", "-1200", 400, "cpu.access-ci.org=0,gpu.access-ci.org=400", false},
		{"gpu.access-ci.org", "supplement", "50", 450, "cpu.access-ci.org=0,gpu.access-ci.org=uncapped", true},
		{"cpu.access-ci.org", "extension", "0", 450, "cpu.access-ci.org=0,gpu.access-ci.org=uncapped", false},
	} {
		if step.uncapped {
			if _, err := database.Exec(`UPDATE compute_allocation_resource_mappings SET su_amount = NULL WHERE compute_cluster_resource_id =
				(SELECT id FROM compute_cluster_resources WHERE name = $1)`, step.resource); err != nil {
				t.Fatalf("uncap %s: %v", step.resource, err)
			}
		}
		deliverRPC(t, database, map[string]any{"ResourceList": []any{step.resource}, "AllocationType": step.allocationType, "ServiceUnitsAllocated": step.sus})
		var total float64
		var mappings []string
		if err := database.Get(&total, "SELECT su_amount FROM compute_allocations"); err != nil {
			t.Fatalf("read allocation: %v", err)
		}
		if err := database.Select(&mappings, `SELECT r.name || '=' || COALESCE(m.su_amount::text, 'uncapped') FROM compute_allocation_resource_mappings m
			JOIN compute_cluster_resources r ON r.id = m.compute_cluster_resource_id ORDER BY r.name`); err != nil {
			t.Fatalf("read mappings: %v", err)
		}
		if total != step.total || strings.Join(mappings, ",") != step.mappings {
			t.Errorf("after %s %s %s: got %g SUs with %v, want %g with %q",
				step.allocationType, step.resource, step.sus, total, mappings, step.total, step.mappings)
		}
	}

	var projectID string
	if err := database.Get(&projectID, "SELECT id FROM projects LIMIT 1"); err != nil {
		t.Fatalf("read project id: %v", err)
	}
	member := baseRACBody()
	member["ProjectID"], member["ResourceList"] = projectID, []any{"gpu.access-ci.org"}
	memberPkt := insertPacket(t, database, "request_account_create", member)
	accounts := NewRequestAccountCreateHandler(svc, testClusterID, &fakeAmieClient{}, newTestAuditService(database), nil)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return accounts.Handle(ctx, tx, map[string]any{"type": memberPkt.Type, "body": member}, memberPkt, "")
	}); err != nil {
		t.Fatalf("request_account_create: %v", err)
	}
	var quotas []string
	if err := database.Select(&quotas, `SELECT u.email || ':' || r.name || '=' || COALESCE(q.su_amount::text, 'uncapped') FROM compute_allocation_membership_resource_quotas q
		JOIN compute_cluster_resources r ON r.id = q.compute_cluster_resource_id
		JOIN compute_allocation_memberships m ON m.id = q.compute_allocation_membership_id
		JOIN users u ON u.id = m.user_id ORDER BY 1`); err != nil {
		t.Fatalf("read quotas: %v", err)
	}
	want := "pat.first@baseline.example.edu:cpu.access-ci.org=uncapped,pat.first@baseline.example.edu:gpu.access-ci.org=uncapped," +
		"sam.userman@user.example.edu:gpu.access-ci.org=uncapped"
	if got := strings.Join(quotas, ","); got != want {
		t.Errorf("quotas: got %q, want %q", got, want)
	}

	// A renewal carries the member onto the new allocation with the resources they were put on.
	deliverRPC(t, database, map[string]any{"ResourceList": []any{"cpu.access-ci.org"}, "AllocationType": "renewal", "ServiceUnitsAllocated": "300",
		"StartDate": "2027-01-01", "EndDate": "2028-01-01"})
	var carried int
	if err := database.Get(&carried, `SELECT count(*) FROM compute_allocation_membership_resource_quotas q
		JOIN compute_allocation_memberships m ON m.id = q.compute_allocation_membership_id
		JOIN users u ON u.id = m.user_id WHERE u.email = 'sam.userman@user.example.edu'`); err != nil || carried != 2 {
		t.Errorf("member quotas after renewal: got %d (%v), want 2, one per allocation", carried, err)
	}
}

// Make sure a repeat packet attaches a missing resource and creates a missing
// PI membership inside the packet tx, which holds a lock on the allocation row.
func TestRequestProjectCreate_RepeatCompletesAllocation(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestCoreService(database)
	h := NewRequestProjectCreateHandler(svc, testClusterID, &fakeAmieClient{}, newTestAuditService(database), nil)

	first := baseRPCBody()
	firstPkt := insertPacket(t, database, "request_project_create", first)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": firstPkt.Type, "body": first}, firstPkt, "")
	}); err != nil {
		t.Fatalf("first Handle: %v", err)
	}
	if _, err := svc.CreateComputeClusterResource(context.Background(), &models.ComputeClusterResource{
		Name: "compute.access-ci.org", ResourceType: "slurm", ComputeClusterID: testClusterID,
	}); err != nil {
		t.Fatalf("seed catalog resource: %v", err)
	}
	// As left by a first delivery before allocations were created in the packet tx.
	if _, err := database.Exec("DELETE FROM compute_allocation_memberships"); err != nil {
		t.Fatalf("delete membership: %v", err)
	}

	second := baseRPCBody()
	second["AllocationType"] = "supplement"
	secondPkt := insertPacket(t, database, "request_project_create", second)
	if err := runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
		return h.Handle(ctx, tx, map[string]any{"type": secondPkt.Type, "body": second}, secondPkt, "")
	}); err != nil {
		t.Fatalf("second Handle: %v", err)
	}
	for _, table := range []string{"compute_allocation_resource_mappings", "compute_allocation_memberships"} {
		if got := countRows(t, database, table); got != 1 {
			t.Errorf("%s: got %d, want 1", table, got)
		}
	}
}

// Make sure a retried first delivery grants its SUs once, when the first try
// failed after creating the allocation.
func TestRequestProjectCreate_RetryAfterFailureGrantsOnce(t *testing.T) {
	database := setupTestDB(t)
	amie := &fakeAmieClient{FailWith: errors.New("simulated AMIE outage")}
	h := NewRequestProjectCreateHandler(newTestCoreService(database), testClusterID, amie, newTestAuditService(database), nil)

	body := baseRPCBody()
	pkt := insertPacket(t, database, "request_project_create", body)
	handle := func() error {
		return runHandlerInTx(t, database, func(ctx context.Context, tx *sql.Tx) error {
			return h.Handle(ctx, tx, map[string]any{"type": pkt.Type, "body": body}, pkt, "")
		})
	}
	if err := handle(); err == nil {
		t.Fatal("first Handle: expected the reply failure")
	}
	amie.FailWith = nil
	if err := handle(); err != nil {
		t.Fatalf("retry Handle: %v", err)
	}

	if got := allocationAfter(t, database); got.SUAmount != 1000 {
		t.Errorf("su_amount: got %g, want 1000", got.SUAmount)
	}
}

// silence unused-import false positives when only some tests reference these.
var _ = model.AuditCreatePerson
