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

	survivor := seedUser(t, database, fmt.Sprintf("survivor-%s@example.edu", uuid.NewString()))
	retiring := seedUser(t, database, fmt.Sprintf("retiring-%s@example.edu", uuid.NewString()))
	admin := seedUser(t, database, fmt.Sprintf("admin-%s@example.edu", uuid.NewString()))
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
		"an account neither user holds":     {kept, append(accounts(uuid.NewString()), dropped...)},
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
	user := func(name string) string {
		return seedUser(t, database, fmt.Sprintf("%s-%s@example.edu", name, uuid.NewString()))
	}
	survivor, retiring, other := user("survivor"), user("retiring"), user("other")
	project := func(pi string, tags map[string]string) string {
		p, err := svc.CreateProject(ctx(), &models.Project{Title: "merge-" + uuid.NewString()[:8], ProjectPIID: pi})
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
	for name, picks := range map[string][2][]string{
		"two roles kept on one project": {roles(shared, retiring, shared, survivor), nil},
	} {
		if _, err := svc.MergeUsers(ctx(), survivor, retiring, picks[0], picks[1], "admin"); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("%s: got %v, want ErrInvalidInput", name, err)
		}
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
	user := func(name string) string {
		return seedUser(t, database, fmt.Sprintf("%s-%s@example.edu", name, uuid.NewString()))
	}
	svc.EventBus().SubscribeUserIdentityDeleted("test-subscriber", func(context.Context, models.UserIdentity) error { return nil })
	svc.EventBus().SubscribeComputeAllocationMembershipDeleted("test-subscriber", func(context.Context, models.ComputeAllocationMembership) error { return nil })
	svc.EventBus().SubscribeComputeAllocationMembershipUpdated("test-subscriber", func(context.Context, models.ComputeAllocationMembership) error { return nil })
	survivor, retiring, admin, pi := user("survivor"), user("retiring"), user("admin"), user("pi")
	seedPrivilegesGrant(t, database, admin)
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
	membership := func(userID string, status models.AllocationStatus) string {
		m, err := svc.CreateComputeAllocationMembership(ctx(), &models.ComputeAllocationMembership{ComputeAllocationID: allocation, UserID: userID, MembershipStatus: status})
		if err != nil {
			t.Fatalf("create membership: %v", err)
		}
		return m.ID
	}
	droppedMembership, keptMembership := membership(survivor, models.INACTIVE), membership(retiring, models.ACTIVE)
	_, allocation = newClusterAllocation(t, svc, pi)
	loneMembership := membership(retiring, models.ACTIVE)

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
		g, err := svc.privileges.Find(ctx(), userID, privilege)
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
	if err := database.Get(&left, "SELECT count(*) FROM user_identities WHERE id = $1", droppedIdentity); err != nil || left != 0 {
		t.Errorf("dropped identity: %d left (%v)", left, err)
	}
	if err := database.Get(&left, "SELECT count(*) FROM compute_allocation_memberships WHERE id = $1", droppedMembership); err != nil || left != 0 {
		t.Errorf("dropped membership: %d left (%v)", left, err)
	}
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
	survivor := seedUser(t, database, fmt.Sprintf("survivor-%s@example.edu", uuid.NewString()))
	retiring := seedUser(t, database, fmt.Sprintf("retiring-%s@example.edu", uuid.NewString()))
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
	if _, err := svc.CreateComputeAllocationMembership(ctx(), &models.ComputeAllocationMembership{ComputeAllocationID: allocID, UserID: member, MembershipStatus: models.ACTIVE}); err != nil {
		t.Fatalf("seed membership: %v", err)
	}
	if err := svc.DeleteUser(ctx(), member); err != nil {
		t.Fatalf("delete user: %v", err)
	}
	if left, _ := svc.memberships.FindByUser(ctx(), member); len(left) != 0 {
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
