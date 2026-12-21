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

package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// Make sure a merge keeps the accounts the admin kept and deletes the dropped ones, refuses picks that leave an account
// unnamed or keep two or none of two on a cluster, publishes each delete event, records the admin and publishes user::merge.
func TestMergeUsers_KeepsTheAccountsTheAdminKept(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	svc.EventBus().SubscribeComputeClusterUserDeleted("test-subscriber", func(context.Context, models.ComputeClusterUser) error { return nil })
	svc.EventBus().SubscribeUserMerged("test-subscriber", func(context.Context, models.UserMerge) error { return nil })

	survivor, retiring, admin := seedNamedUser(t, database, "survivor"), seedNamedUser(t, database, "retiring"), seedNamedUser(t, database, "admin")
	account := func(userID string, cluster *models.ComputeCluster) *models.ComputeClusterUser {
		cu, err := svc.CreateComputeClusterUser(ctx(), &models.ComputeClusterUser{
			ComputeClusterID: cluster.ID,
			UserID:           userID,
			LocalUsername:    "merge-" + uuid.NewString()[:8],
		})
		if err != nil {
			t.Fatalf("create compute cluster user: %v", err)
		}
		return cu
	}
	cluster := func() *models.ComputeCluster {
		c, err := svc.CreateComputeCluster(ctx(), &models.ComputeCluster{Name: "merge-" + uuid.NewString()[:8]})
		if err != nil {
			t.Fatalf("create cluster: %v", err)
		}
		return c
	}
	keepsSurvivor, keepsRetiring, onlyRetiring := cluster(), cluster(), cluster()
	keptSurvivor, deletedRetiring := account(survivor, keepsSurvivor), account(retiring, keepsSurvivor)
	deletedSurvivor, keptRetiring := account(survivor, keepsRetiring), account(retiring, keepsRetiring)
	moved := account(retiring, onlyRetiring)

	accounts := func(ids ...string) (picks []string) {
		for _, id := range ids {
			picks = append(picks, userMergeOptionID(models.UserMergeComputeClusterUser, id))
		}
		return
	}
	kept, dropped := accounts(keptSurvivor.ID, keptRetiring.ID, moved.ID), accounts(deletedRetiring.ID, deletedSurvivor.ID)
	for name, picks := range map[string][2][]string{
		"an account left unnamed":           {accounts(keptSurvivor.ID, keptRetiring.ID), dropped},
		"both accounts on a cluster kept":   {accounts(keptSurvivor.ID, keptRetiring.ID, moved.ID, deletedRetiring.ID), accounts(deletedSurvivor.ID)},
		"neither account on a cluster kept": {accounts(keptSurvivor.ID, moved.ID), accounts(deletedRetiring.ID, deletedSurvivor.ID, keptRetiring.ID)},
	} {
		if _, err := svc.MergeUsers(ctx(), survivor, retiring, picks[0], picks[1], admin); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%s: got %v, want ErrInvalidInput", name, err)
		}
	}
	if _, err := svc.MergeUsers(ctx(), survivor, retiring, kept, dropped, admin); err != nil {
		t.Fatalf("merge: %v", err)
	}

	for _, cu := range []*models.ComputeClusterUser{keptSurvivor, keptRetiring, moved} {
		if after, err := svc.GetComputeClusterUser(ctx(), cu.ID); err != nil || after.UserID != survivor {
			t.Errorf("kept account %s: got %+v, %v, want owner %s", cu.LocalUsername, after, err, survivor)
		}
	}
	deliveries, err := svc.EventBus().ListDeliveries(ctx(), "", "", 10)
	if err != nil {
		t.Fatalf("list deliveries: %v", err)
	}
	deleted := map[string]bool{deletedRetiring.ID: true, deletedSurvivor.ID: true}
	if len(deliveries) != len(deleted)+1 {
		t.Fatalf("expected a delete event per deleted account and one merge event, got %+v", deliveries)
	}
	for _, d := range deliveries {
		switch events.EventType(d.Event.EventType) {
		case events.ComputeClusterUserDeleteEvent:
			var got models.ComputeClusterUser
			if err := json.Unmarshal(d.Event.Payload, &got); err != nil || !deleted[got.ID] {
				t.Errorf("delete event is for %s, %v, want one of %v", got.ID, err, deleted)
			}
			delete(deleted, got.ID)
		case events.UserMergeEvent:
			var got models.UserMerge
			want := []string{deletedRetiring.ID, keptRetiring.ID, moved.ID, deletedSurvivor.ID}
			slices.Sort(want)
			if err := json.Unmarshal(d.Event.Payload, &got); err != nil {
				t.Fatalf("decode merge event: %v", err)
			}
			slices.Sort(got.ComputeClusterUserIDs)
			if got.SurvivingUserID != survivor || got.RetiringUserID != retiring || !slices.Equal(got.ComputeClusterUserIDs, want) {
				t.Errorf("merge event: got %+v, want %s into %s with accounts %v", got, retiring, survivor, want)
			}
		default:
			t.Errorf("unexpected %s event", d.Event.EventType)
		}
	}

	var details string
	if err := database.Get(&details, "SELECT details FROM audit_events WHERE event_type = $1 AND entity_id = $2", userAuditMerged, survivor); err != nil {
		t.Fatalf("read merge audit: %v", err)
	}
	for _, want := range []string{admin, retiring, deletedRetiring.ID, deletedSurvivor.ID} {
		if !strings.Contains(details, want) {
			t.Errorf("merge audit %s does not name %s", details, want)
		}
	}
}

// Make sure a merge keeps the project roles the admin kept, moves led projects,
// refuses two roles on one project, and removes the roles on projects the merged user leads.
func TestMergeUsers_KeepsTheProjectRolesTheAdminKept(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	survivor, retiring, other := seedNamedUser(t, database, "survivor"), seedNamedUser(t, database, "retiring"), seedNamedUser(t, database, "other")
	project := func(pi string, tags map[string]string) string {
		p, err := svc.CreateProject(ctx(), &models.Project{OriginatedID: "T-" + uuid.NewString(), Title: "merge-" + uuid.NewString()[:8], ProjectPIID: pi})
		if err != nil {
			t.Fatalf("create project: %v", err)
		}
		for u, role := range tags {
			if err := svc.EnsureProjectMembership(ctx(), p.ID, u, role); err != nil {
				t.Fatalf("tag %s: %v", role, err)
			}
		}
		return p.ID
	}
	led := project(retiring, map[string]string{survivor: "CO_PI"})
	own := project(survivor, map[string]string{retiring: "ALLOCATION_MANAGER"})
	shared := project(other, map[string]string{retiring: "CO_PI", survivor: "ALLOCATION_MANAGER"})

	roles := func(projectAndUser ...string) (picks []string) {
		for i := 0; i < len(projectAndUser); i += 2 {
			picks = append(picks, userMergeOptionID(models.UserMergeProjectRole, projectAndUser[i], projectAndUser[i+1]))
		}
		return
	}
	if _, err := svc.MergeUsers(ctx(), survivor, retiring, roles(shared, retiring, shared, survivor), nil, "admin"); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("two roles kept on one project: got %v, want ErrInvalidInput", err)
	}
	kept, dropped := roles(shared, retiring), roles(shared, survivor)
	if _, err := svc.MergeUsers(ctx(), survivor, retiring, kept, dropped, "admin"); err != nil {
		t.Fatalf("merge: %v", err)
	}

	if p, err := svc.GetProject(ctx(), led); err != nil || p.ProjectPIID != survivor {
		t.Errorf("led project: %+v (%v), want PI %s", p, err, survivor)
	}
	for p, want := range map[string]string{led: "", own: "", shared: survivor + ":CO_PI"} {
		var tags []string
		err := database.SelectContext(ctx(), &tags, `SELECT user_id || ':' || role FROM project_memberships WHERE project_id = $1`, p)
		got := strings.Join(tags, "")
		if err != nil || got != want {
			t.Errorf("project %s tags: %q (%v), want %q", p, got, err, want)
		}
	}
}

// Make sure a merge leaves the survivor with exactly the kept identities, memberships, privileges and roles,
// deletes the dropped ones, refuses dropping a lone membership and strips the retiring user.
func TestMergeUsers_KeepsTheIdentitiesMembershipsAndGrantsTheAdminKept(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	svc.EventBus().SubscribeUserIdentityDeleted("test-subscriber", func(context.Context, models.UserIdentity) error { return nil })
	svc.EventBus().SubscribeComputeAllocationMembershipDeleted("test-subscriber", func(context.Context, models.ComputeAllocationMembership) error { return nil })
	svc.EventBus().SubscribeComputeAllocationMembershipUpdated("test-subscriber", func(context.Context, models.ComputeAllocationMembership) error { return nil })
	survivor, retiring, admin, pi := seedNamedUser(t, database, "survivor"), seedNamedUser(t, database, "retiring"), seedNamedUser(t, database, "admin"), seedNamedUser(t, database, "pi")
	seedPrivilege(t, database, admin, models.PrivilegesGrant)
	seedPrivilege(t, database, admin, models.RolesManage)

	identity := func(userID string) string {
		e, err := svc.CreateUserIdentity(ctx(), &models.UserIdentity{UserID: userID, Source: "test", ExternalID: uuid.NewString()})
		if err != nil {
			t.Fatalf("create identity: %v", err)
		}
		return e.ID
	}
	ownIdentity, keptIdentity, droppedIdentity := identity(survivor), identity(retiring), identity(retiring)

	_, allocation := newClusterAllocation(t, svc, pi)
	membership := func(userID string, status models.ComputeAllocationMembershipStatus) string {
		m, err := svc.CreateComputeAllocationMembership(ctx(), &models.ComputeAllocationMembership{ComputeAllocationID: allocation, UserID: userID, MembershipStatus: status})
		if err != nil {
			t.Fatalf("create membership: %v", err)
		}
		return m.ID
	}
	droppedMembership, keptMembership := membership(survivor, models.ComputeAllocationMembershipInactive), membership(retiring, models.ComputeAllocationMembershipActive)
	_, allocation = newClusterAllocation(t, svc, pi)
	loneMembership := membership(retiring, models.ComputeAllocationMembershipActive)

	seedPrivilege(t, database, retiring, models.ClustersRead)
	seedPrivilege(t, database, retiring, models.ProjectsRead)
	// Both hold this one alike, so it is the survivor's option alone.
	seedPrivilege(t, database, survivor, models.UsersRead)
	seedPrivilege(t, database, retiring, models.UsersRead)
	role, err := svc.CreateRole(ctx(), "merge-"+uuid.NewString()[:8], "", admin)
	if err != nil {
		t.Fatalf("create role: %v", err)
	}
	if _, err := svc.GrantRoleToUser(ctx(), retiring, role.ID, admin, ""); err != nil {
		t.Fatalf("grant role: %v", err)
	}

	id := userMergeOptionID
	grant := func(userID string, privilege models.PrivilegeKey) string {
		g, err := svc.userPrivileges.Find(ctx(), userID, privilege)
		if err != nil || g == nil {
			t.Fatalf("find %s grant: %v", privilege, err)
		}
		return id(models.UserMergePrivilege, g.ID)
	}
	kept := []string{
		id(models.UserMergeUserIdentity, ownIdentity), id(models.UserMergeUserIdentity, keptIdentity),
		id(models.UserMergeComputeAllocationMembership, keptMembership),
		id(models.UserMergeComputeAllocationMembership, loneMembership),
		grant(retiring, models.ClustersRead), id(models.UserMergeRole, role.ID, retiring),
	}
	dropped := []string{
		id(models.UserMergeUserIdentity, droppedIdentity),
		id(models.UserMergeComputeAllocationMembership, droppedMembership),
		grant(retiring, models.ProjectsRead), grant(survivor, models.UsersRead),
	}
	lone := slices.Index(kept, id(models.UserMergeComputeAllocationMembership, loneMembership))
	if _, err := svc.MergeUsers(ctx(), survivor, retiring, slices.Delete(slices.Clone(kept), lone, lone+1), append(slices.Clone(dropped), kept[lone]), pi); !errors.Is(err, ErrInvalidInput) {
		t.Fatalf("a lone membership dropped: got %v, want ErrInvalidInput", err)
	}
	if _, err := svc.MergeUsers(ctx(), survivor, retiring, kept, dropped, pi); err != nil {
		t.Fatalf("merge: %v", err)
	}

	for query, want := range map[string][]string{
		"SELECT id FROM user_identities WHERE user_id = $1":                {ownIdentity, keptIdentity},
		"SELECT id FROM compute_allocation_memberships WHERE user_id = $1": {keptMembership, loneMembership},
		"SELECT privilege FROM user_privileges WHERE user_id = $1":         {string(models.ClustersRead)},
		"SELECT role_id FROM user_roles WHERE user_id = $1":                {role.ID},
	} {
		var got []string
		if err := database.Select(&got, query, survivor); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		slices.Sort(got)
		slices.Sort(want)
		if !slices.Equal(got, want) {
			t.Errorf("%s: survivor holds %v, want %v", query, got, want)
		}
		if err := database.Select(&got, query, retiring); err != nil || len(got) != 0 {
			t.Errorf("%s: retiring user still holds %v (%v)", query, got, err)
		}
	}
	var left int
	for published, want := range map[events.EventType]int{events.UserIdentityDeleteEvent: 1, events.ComputeAllocationMembershipDeleteEvent: 1, events.ComputeAllocationMembershipUpdateEvent: 2} {
		if err := database.Get(&left, "SELECT count(*) FROM events WHERE event_type = $1", string(published)); err != nil || left != want {
			t.Errorf("%s events: %d (%v), want %d", published, left, err, want)
		}
	}
}

// Make sure the choices group what the merged user holds once and show an item both hold alike once.
func TestUserMergeChoices_GroupWhatTheMergedUserHoldsOnce(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	survivor, retiring := seedNamedUser(t, database, "survivor"), seedNamedUser(t, database, "retiring")
	cluster, err := svc.CreateComputeCluster(ctx(), &models.ComputeCluster{Name: "merge-" + uuid.NewString()[:8]})
	if err != nil {
		t.Fatalf("create cluster: %v", err)
	}
	for _, userID := range []string{survivor, retiring} {
		if _, err := svc.CreateUserIdentity(ctx(), &models.UserIdentity{UserID: userID, Source: "access", ExternalID: uuid.NewString()}); err != nil {
			t.Fatalf("create identity: %v", err)
		}
		if _, err := svc.CreateComputeClusterUser(ctx(), &models.ComputeClusterUser{ComputeClusterID: cluster.ID, UserID: userID, LocalUsername: "merge-" + uuid.NewString()[:8]}); err != nil {
			t.Fatalf("create compute cluster user: %v", err)
		}
		seedPrivilege(t, database, userID, models.UsersRead)
	}

	choices, err := svc.UserMergeChoices(ctx(), survivor, retiring)
	if err != nil {
		t.Fatalf("list choices: %v", err)
	}
	var sizes []int
	for _, choice := range choices {
		sizes = append(sizes, len(choice))
	}
	// Each identity, the two accounts on the cluster, the privilege both hold alike.
	if want := []int{1, 1, 2, 1}; !slices.Equal(sizes, want) {
		t.Fatalf("options per choice: got %v, want %v in %+v", sizes, want, choices)
	}
	if got := choices[3][0].UserID; got != survivor {
		t.Errorf("shared privilege: held by %s, want the survivor %s", got, survivor)
	}
}

// Make sure a merge offers acceptances and usage, keeps the picked ones, moves the
// storages of a kept account, releases the retiring user's others, and leaves it nothing but its record.
func TestMergeUsers_LeavesTheRetiringUserOnlyItsRecord(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	survivor, retiring, admin, pi := seedNamedUser(t, database, "survivor"), seedNamedUser(t, database, "retiring"), seedNamedUser(t, database, "admin"), seedNamedUser(t, database, "pi")
	clusterID, keptAllocation := newClusterAllocation(t, svc, pi)
	accountClusterID, droppedAllocation := newClusterAllocation(t, svc, pi)
	seed := func(query string, args ...any) string {
		id := uuid.NewString()
		if _, err := database.Exec(query, append([]any{id}, args...)...); err != nil {
			t.Fatalf("%s: %v", query, err)
		}
		return id
	}
	agreement := func() string {
		return seed("INSERT INTO user_agreements (id, title, version_label, body_md, body_hash, created_by) VALUES ($1, 'Terms', $2, 'b', 'h', $3)", uuid.NewString()[:8], admin)
	}
	accept := func(userID, agreementID string) string {
		return seed("INSERT INTO user_agreement_acceptances (id, user_id, agreement_id, body_hash) VALUES ($1, $2, $3, 'h')", userID, agreementID)
	}
	use := func(allocationID string) {
		seed("INSERT INTO compute_allocation_usages (id, compute_allocation_id, calculated_time, user_id) VALUES ($1, $2, now(), $3)", allocationID, retiring)
	}
	storage := func(clusterID string) string {
		return seed(`INSERT INTO storages (id, compute_cluster_id, user_id, path, owner, "group", mode) VALUES ($1, $2, $3, $4, 'o', 'g', '0700')`, clusterID, retiring, "/home/"+uuid.NewString()[:8])
	}
	both, retiringOnly := agreement(), agreement()
	survivorAcceptance := accept(survivor, both)
	accept(retiring, both)
	keptAcceptance := accept(retiring, retiringOnly)
	use(keptAllocation)
	use(droppedAllocation)
	account, err := svc.CreateComputeClusterUser(ctx(), &models.ComputeClusterUser{ComputeClusterID: accountClusterID, UserID: retiring, LocalUsername: "merge-" + uuid.NewString()[:8]})
	if err != nil {
		t.Fatalf("create compute cluster user: %v", err)
	}
	released, moved := storage(clusterID), storage(accountClusterID)

	choices, err := svc.UserMergeChoices(ctx(), survivor, retiring)
	if err != nil {
		t.Fatalf("list choices: %v", err)
	}
	// The acceptance both hold alike is the survivor's option alone.
	if got := len(slices.Concat(choices...)); got != 5 {
		t.Fatalf("got %d options, want 5: %+v", got, choices)
	}
	id := userMergeOptionID
	kept := []string{
		id(models.UserMergeAgreementAcceptance, survivorAcceptance), id(models.UserMergeAgreementAcceptance, keptAcceptance),
		id(models.UserMergeComputeAllocationUsage, keptAllocation, retiring), id(models.UserMergeComputeClusterUser, account.ID),
	}
	dropped := []string{id(models.UserMergeComputeAllocationUsage, droppedAllocation, retiring)}
	if _, err := svc.MergeUsers(ctx(), survivor, retiring, kept, dropped, admin); err != nil {
		t.Fatalf("merge: %v", err)
	}

	var holders []string
	if err := database.Select(&holders, `SELECT table_name FROM information_schema.columns
		WHERE table_schema = current_schema() AND column_name = 'user_id' AND table_name <> 'users'`); err != nil {
		t.Fatalf("list user columns: %v", err)
	}
	for _, table := range holders {
		var left int
		if err := database.Get(&left, `SELECT count(*) FROM "`+table+`" WHERE user_id = $1`, retiring); err != nil || left != 0 {
			t.Errorf("%s: the retiring user still holds %d rows (%v)", table, left, err)
		}
	}
	for query, want := range map[string]string{
		"SELECT string_agg(id, ',' ORDER BY id) FROM user_agreement_acceptances WHERE user_id = $1":       strings.Join(slices.Sorted(slices.Values([]string{survivorAcceptance, keptAcceptance})), ","),
		"SELECT string_agg(compute_allocation_id, ',') FROM compute_allocation_usages WHERE user_id = $1": keptAllocation,
		"SELECT string_agg(id, ',') FROM storages WHERE user_id = $1 AND status = 'active'":               moved,
	} {
		var got string
		if err := database.Get(&got, query, survivor); err != nil || got != want {
			t.Errorf("%s: got %s (%v), want %s", query, got, err, want)
		}
	}
	var status string
	if err := database.Get(&status, "SELECT status FROM storages WHERE id = $1 AND user_id IS NULL", released); err != nil || status != "pending_deletion" {
		t.Errorf("retiring user's storage: status %q (%v), want a released pending_deletion", status, err)
	}
}

// Make sure a merge waiting on a cluster account another transaction holds
// does not block that transaction from inserting a row that references the user.
func TestMergeUsers_LetsALockHolderReferenceTheUser(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	survivor := seedUser(t, database, fmt.Sprintf("survivor-%s@example.edu", uuid.NewString()))
	cu := newClusterUser(t, svc, database)

	hold, err := database.Begin()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = hold.Rollback() }()
	if _, err := hold.Exec("SELECT id FROM compute_cluster_users WHERE id = $1 FOR UPDATE", cu.ID); err != nil {
		t.Fatal(err)
	}
	merged := make(chan error, 1)
	go func() {
		_, err := svc.MergeUsers(ctx(), survivor, cu.UserID, []string{userMergeOptionID(models.UserMergeComputeClusterUser, cu.ID)}, nil, "admin")
		merged <- err
	}()
	for n, deadline := 0, time.Now().Add(5*time.Second); n < 1; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("merge never blocked on the cluster account lock")
		}
		if err := database.Get(&n, "SELECT count(*) FROM pg_stat_activity WHERE wait_event_type = 'Lock'"); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := hold.Exec("INSERT INTO user_identities (id, user_id, source, external_id) VALUES ($1, $2, 'test', $3)",
		uuid.NewString(), cu.UserID, uuid.NewString()); err != nil {
		t.Fatalf("insert identity while the merge waits: %v", err)
	}
	if err := hold.Commit(); err != nil {
		t.Fatal(err)
	}
	if err := <-merged; err != nil {
		t.Fatalf("merge: %v", err)
	}
}

func TestDeleteUser_RemovesTheirAllocationMemberships(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	_, allocID := newClusterAllocation(t, svc, seedUser(t, database, "pi@example.edu"))
	member := seedUser(t, database, "member@example.edu")
	if _, err := svc.CreateComputeAllocationMembership(ctx(), &models.ComputeAllocationMembership{ComputeAllocationID: allocID, UserID: member, MembershipStatus: models.ComputeAllocationMembershipActive}); err != nil {
		t.Fatalf("seed membership: %v", err)
	}
	if err := svc.DeleteUser(ctx(), member); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	if left, _ := svc.allocMemberships.FindByUser(ctx(), member); len(left) != 0 {
		t.Fatalf("%d memberships left", len(left))
	}
}

func TestDeleteUser_RefusesAUserStillReferenced(t *testing.T) {
	database := setupTestDB(t)
	svc := newTestService(database)
	pi := seedUser(t, database, "pi@example.edu")
	newClusterAllocation(t, svc, pi)
	if err := svc.DeleteUser(ctx(), pi); !errors.Is(err, ErrInUse) {
		t.Fatalf("delete a project PI: %v, want ErrInUse", err)
	}
}
