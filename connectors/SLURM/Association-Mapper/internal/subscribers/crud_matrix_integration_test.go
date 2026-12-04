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

// Drives the core service, its stored events and this connector against a live SLURM,
// and checks SLURM after every create, read, update and delete of QoS and resource limits.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math/rand"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/jmoiron/sqlx"

	slurmdb "github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/db"
	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/qos"
	operations "github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/db/dbtest"
	"github.com/apache/airavata-custos/internal/tracing/tracingtest"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

const matrixCluster = "artisan"

type matrix struct {
	t       *testing.T
	db      *sqlx.DB
	bus     *events.Bus
	slurm   *operations.Client
	seen    map[string]bool
	checks  int
	retries int
}

// drain delivers every stored event not yet delivered, oldest first, the way the worker does.
func (m *matrix) drain() {
	m.t.Helper()
	var rows []struct {
		ID        string          `db:"id"`
		EventType string          `db:"event_type"`
		Payload   json.RawMessage `db:"payload"`
	}
	if err := m.db.Select(&rows, `SELECT id, event_type, payload FROM events ORDER BY created_at, id`); err != nil {
		m.t.Fatalf("read events: %v", err)
	}
	for _, r := range rows {
		if m.seen[r.ID] {
			continue
		}
		m.seen[r.ID] = true
		// The worker retries a failed delivery; a slow SLURM answer is the only failure retried here.
		err := m.bus.PublishSync(tracingtest.Context(), events.EventType(r.EventType), r.Payload)
		for try := 0; err != nil && (strings.Contains(err.Error(), "could not be restored") || strings.Contains(err.Error(), "deadline exceeded")) && try < 3; try++ {
			m.retries++
			err = m.bus.PublishSync(tracingtest.Context(), events.EventType(r.EventType), r.Payload)
		}
		if err != nil {
			m.t.Fatalf("deliver %s: %v", r.EventType, err)
		}
	}
}

func tresString(list []operations.TRES) string {
	parts := []string{}
	for _, t := range list {
		name := t.Type
		if t.Name != "" {
			name += "/" + t.Name
		}
		parts = append(parts, fmt.Sprintf("%s=%d", name, int64(t.Count)))
	}
	sort.Strings(parts)
	return strings.Join(parts, ",")
}

// limitStrings renders stored limits the way tresString renders SLURM's: limit, max_minutes, max_per_job, max_per_user.
func limitStrings(limits []qos.ResourceLimit) [4]string {
	var lists [4][]string
	for _, l := range limits {
		for i, n := range []*int64{l.Limit, l.MaxMinutes, l.MaxPerJob, l.MaxPerUser} {
			if n != nil {
				lists[i] = append(lists[i], fmt.Sprintf("%s=%d", l.ResourceType, *n))
			}
		}
	}
	var out [4]string
	for i := range lists {
		sort.Strings(lists[i])
		out[i] = strings.Join(lists[i], ",")
	}
	return out
}

// tres lifts resource limits to QoS TRES limits, which add the per-user count.
func tres(limits []models.ResourceLimit) []qos.ResourceLimit {
	out := make([]qos.ResourceLimit, len(limits))
	for i, l := range limits {
		out[i].ResourceLimit = l
	}
	return out
}

func sortedQoS(q []string) string {
	return strings.Join(slices.Sorted(slices.Values(q)), ",")
}

// assoc returns the live association of account and user, nil when SLURM has none.
func (m *matrix) assoc(account, user string) *operations.Association {
	m.t.Helper()
	list, err := m.slurm.ListAssociations(operations.AssocFilter{Cluster: matrixCluster, Account: account, User: user})
	if err != nil {
		m.t.Fatalf("list associations %s/%s: %v", account, user, err)
	}
	for _, a := range list {
		if a.Account == account && a.User == user {
			return &a
		}
	}
	return nil
}

// expectAssoc checks the live association carries exactly limits, and exactly qos when qos is set.
// SLURM reads back a parent's max where the association sets none, so parents lists those levels, nearest first.
func (m *matrix) expectAssoc(what, account, user string, qos []string, limits []models.ResourceLimit, parents ...[]models.ResourceLimit) {
	m.t.Helper()
	m.checks++
	a := m.assoc(account, user)
	if a == nil {
		m.t.Errorf("%s: no association %s/%s", what, account, user)
		return
	}
	effective := slices.Clone(limits)
	for i := range effective {
		effective[i].Limit, effective[i].MaxMinutes = nil, nil
	}
	for _, parent := range parents {
		for _, l := range parent {
			if l.MaxPerJob != nil && !slices.ContainsFunc(effective, func(e models.ResourceLimit) bool { return e.ResourceType == l.ResourceType && e.MaxPerJob != nil }) {
				effective = append(effective, models.ResourceLimit{ResourceType: l.ResourceType, MaxPerJob: l.MaxPerJob})
			}
		}
	}
	want := limitStrings(tres(limits))
	want[2] = limitStrings(tres(effective))[2]
	got := [3]string{tresString(a.Limits.GrpTRES), tresString(a.Limits.GrpTRESMins), tresString(a.Limits.MaxTRESPerJob)}
	if got != [3]string{want[0], want[1], want[2]} {
		m.t.Errorf("%s: %s/%s limits grp|mins|max = %v, want %v", what, account, user, got, want[:3])
	}
	if len(qos) > 0 && sortedQoS(a.QoS) != sortedQoS(qos) {
		m.t.Errorf("%s: %s/%s qos = %v, want %v", what, account, user, a.QoS, qos)
	}
}

func (m *matrix) expectQoS(what string, q *qos.QoS) {
	m.t.Helper()
	m.checks++
	got, err := m.slurm.GetQoS(q.Name)
	if err != nil || got == nil {
		m.t.Errorf("%s: get qos %s: %v, %v", what, q.Name, got, err)
		return
	}
	num := func(n *int64) string {
		if n == nil {
			return "-"
		}
		return fmt.Sprint(*n)
	}
	want := limitStrings(q.ResourceLimits)
	gotS := fmt.Sprintf("%s|%d|%s|%s|%s|%s|%s|%s", got.Description, got.Priority, num(got.MaxWallPerJob), num(got.MaxJobsPerUser),
		tresString(got.GrpTRES), tresString(got.GrpTRESMins), tresString(got.MaxTRESPerJob), tresString(got.MaxTRESPerUser))
	wantS := fmt.Sprintf("%s|%d|%s|%s|%s|%s|%s|%s", q.Description, q.Priority, num(q.MaxWallMinutesPerJob), num(q.MaxJobsPerUser),
		want[0], want[1], want[2], want[3])
	if gotS != wantS {
		m.t.Errorf("%s: qos %s = %s, want %s", what, q.Name, gotS, wantS)
	}
}

func (m *matrix) must(what string, err error) {
	m.t.Helper()
	if err != nil {
		m.t.Fatalf("%s: %v", what, err)
	}
	m.drain()
}

func (m *matrix) rejected(what string, err error) {
	m.t.Helper()
	m.checks++
	if !errors.Is(err, service.ErrInvalidInput) && !errors.Is(err, service.ErrInUse) {
		m.t.Errorf("%s: got %v, want a rejection", what, err)
	}
	m.drain()
}

func (m *matrix) seedUser(orgID, localUsername, clusterID string) string {
	m.t.Helper()
	id := uuid.NewString()
	if _, err := m.db.Exec(`INSERT INTO users (id, organization_id, first_name, last_name, middle_name, email, status, type) VALUES ($1, $2, 'Test', 'User', '', $3, $4, $5)`,
		id, orgID, localUsername+"-"+id[:8]+"@example.edu", string(models.UserActive), string(models.UserTypeClusterLocal)); err != nil {
		m.t.Fatalf("seed user: %v", err)
	}
	if _, err := m.db.Exec(`INSERT INTO compute_cluster_users (id, compute_cluster_id, user_id, local_username, provisioned_at, approval_status) VALUES ($1, $2, $3, $4, NOW(), 'APPROVED')`,
		uuid.NewString(), clusterID, id, localUsername); err != nil {
		m.t.Fatalf("seed cluster user: %v", err)
	}
	return id
}

func TestQoSAndResourceLimitsCRUDMatrix(t *testing.T) {
	if !operations.IsLocalSlurmConfigAvailable() {
		t.Skip("local SLURM config is not available")
	}
	if deadline, ok := t.Deadline(); ok && time.Until(deadline) < 30*time.Minute {
		t.Skip("takes about 25 minutes; run with -timeout 40m")
	}
	bg := tracingtest.Context()
	database := dbtest.Open(t, dbtest.CoreDSN(t), dbtest.Migrations{FS: slurmdb.MigrationFS(), Dir: "migrations", Name: "slurm"})
	if _, err := database.Exec(`TRUNCATE TABLE compute_clusters, audit_events, event_deliveries, events, event_subscriptions, users, organizations CASCADE`); err != nil {
		t.Fatalf("truncate: %v", err)
	}
	bus, err := events.New(bg, database)
	if err != nil {
		t.Fatalf("bus: %v", err)
	}
	svc := service.New(database, bus)
	slurm := operations.New(os.Getenv("TEST_SLURM_API"), os.Getenv("TEST_SLURM_USER"), os.Getenv("TEST_SLURM_TOKEN"), os.Getenv("TEST_SLURM_API_VERSION"))
	qosSvc := qos.NewService(database, bus, svc)
	sub := NewAssociationSubscriber(slurm, bus, svc, qosSvc, 0, 0)
	sub.RegisterSubscribers("slurm-matrix")
	m := &matrix{t: t, db: database, bus: bus, slurm: slurm, seen: map[string]bool{}}

	suffix := uuid.NewString()[:6]
	qa, qb, qc := "mxa-"+suffix, "mxb-"+suffix, "mxc-"+suffix
	account := "mx-" + suffix
	const user1, user2 = "testuser", "testuser2"
	t.Cleanup(func() {
		for _, u := range []string{user1, user2} {
			slurm.DeleteAssociation(operations.AssocFilter{Cluster: matrixCluster, Account: account, User: u})
		}
		slurm.DeleteAssociation(operations.AssocFilter{Cluster: matrixCluster, Account: account})
		slurm.DeleteAccount(account)
		for _, q := range []string{qa, qb, qc} {
			slurm.DeleteQoS(q)
		}
	})

	// Limit sets every level takes; per-user ones are for a QoS only.
	sets := [][]models.ResourceLimit{
		nil,
		{{ResourceType: "cpu", Limit: ptr(64)}},
		{{ResourceType: "cpu", Limit: ptr(32), MaxMinutes: ptr(6000), MaxPerJob: ptr(8)}},
		{{ResourceType: "cpu", MaxPerJob: ptr(4)}, {ResourceType: "mem", Limit: ptr(4096)}},
		{{ResourceType: "mem", MaxMinutes: ptr(100000), MaxPerJob: ptr(2048)}, {ResourceType: "node", Limit: ptr(2)}},
	}
	qosSets := [][]qos.ResourceLimit{}
	for _, set := range sets {
		qosSets = append(qosSets, tres(set))
	}
	qosSets = append(qosSets,
		[]qos.ResourceLimit{{ResourceLimit: models.ResourceLimit{ResourceType: "cpu"}, MaxPerUser: ptr(16)}},
		[]qos.ResourceLimit{
			{ResourceLimit: models.ResourceLimit{ResourceType: "cpu", Limit: ptr(128)}, MaxPerUser: ptr(8)},
			{ResourceLimit: models.ResourceLimit{ResourceType: "mem", MaxPerJob: ptr(512)}, MaxPerUser: ptr(1024)},
		},
	)

	var orgID = uuid.NewString()
	if _, err := database.Exec(`INSERT INTO organizations (id, originated_id, name) VALUES ($1, $2, 'matrix_org')`, orgID, "MX-"+suffix); err != nil {
		t.Fatalf("seed org: %v", err)
	}
	cluster, err := svc.CreateComputeCluster(bg, &models.ComputeCluster{Name: matrixCluster})
	m.must("create cluster", err)
	u1, u2 := m.seedUser(orgID, user1, cluster.ID), m.seedUser(orgID, user2, cluster.ID)
	project, err := svc.CreateProject(bg, &models.Project{Title: "matrix-" + suffix, ProjectPIID: u1})
	m.must("create project", err)

	// --- QoS definitions: create, read, update in every combination, delete.
	defs := map[string]*qos.QoS{}
	for _, name := range []string{qa, qb, qc} {
		q, err := qosSvc.CreateQoS(bg, &qos.QoS{ComputeClusterID: cluster.ID, Name: name, Description: "matrix " + name, Priority: 5})
		m.must("create qos "+name, err)
		m.expectQoS("create", q)
		defs[name] = q
	}
	q := defs[qc]
	prev := -1
	for i, limits := range qosSets {
		for j, limits2 := range qosSets {
			if i == j || j == prev {
				continue
			}
			// Each pair is a transition: limits, then limits2.
			for k, l := range [][]qos.ResourceLimit{limits, limits2} {
				q.ResourceLimits, q.Priority, q.Description = l, int64((i*7+j+k)%3)*10, fmt.Sprintf("d%d%d%d", i, j, k)
				q.MaxWallMinutesPerJob, q.MaxJobsPerUser = nil, nil
				if (i+j+k)%2 == 0 {
					q.MaxWallMinutesPerJob = ptr(int64(60 + i))
				}
				if (i+k)%3 == 0 {
					q.MaxJobsPerUser = ptr(int64(1 + j))
				}
				updated, err := qosSvc.UpdateQoS(bg, q)
				m.must("update qos", err)
				m.expectQoS(fmt.Sprintf("qos update %d>%d step %d", i, j, k), updated)
				q = updated
			}
			prev = j
		}
	}
	read, err := qosSvc.ListQoS(bg, cluster.ID)
	m.must("list qos", err)
	if len(read) != 3 {
		t.Errorf("cluster lists %d qos, want 3", len(read))
	}
	_, err = qosSvc.CreateQoS(bg, &qos.QoS{ComputeClusterID: cluster.ID, Name: qa})
	if err == nil {
		t.Errorf("duplicate qos name accepted")
	}
	m.must("delete qos c", qosSvc.DeleteQoS(bg, cluster.ID, q.ID))
	if got, err := slurm.GetQoS(qc); err != nil || got != nil {
		t.Errorf("deleted qos still in SLURM: %v, %v", got, err)
	}
	q, err = qosSvc.CreateQoS(bg, &qos.QoS{ComputeClusterID: cluster.ID, Name: qc, ResourceLimits: qosSets[6]})
	m.must("recreate qos c", err)
	m.expectQoS("recreate", q)

	// --- Cluster limits on the root account.
	for _, i := range []int{1, 2, 3, 4, 0, 3, 1, 4, 2, 0} {
		c, err := svc.SetComputeClusterResourceLimits(bg, cluster.ID, sets[i])
		m.must("set cluster limits", err)
		m.expectAssoc(fmt.Sprintf("cluster limits %d", i), "root", "", nil, sets[i])
		if got, _ := svc.GetComputeCluster(bg, cluster.ID); limitStrings(tres(got.ResourceLimits)) != limitStrings(tres(sets[i])) || limitStrings(tres(c.ResourceLimits)) != limitStrings(tres(sets[i])) {
			t.Errorf("cluster limits %d read back %v", i, got.ResourceLimits)
		}
	}

	// --- Allocation and members.
	alloc, err := svc.CreateComputeAllocation(bg, &models.ComputeAllocation{ProjectID: project.ID, Name: account, ComputeClusterID: cluster.ID,
		InitialSUAmount: 10, StartTime: time.Now().UTC(), EndTime: time.Now().UTC().Add(time.Hour),
		ResourceLimits: sets[1]})
	m.must("create allocation", err)
	if len(alloc.ResourceLimits) != 0 {
		t.Errorf("allocation starts with limits %v, want none", alloc.ResourceLimits)
	}
	m.expectAssoc("allocation create", account, "", nil, nil)
	rootQoS := m.assoc(account, "").QoS

	newMember := func(userID string) *models.ComputeAllocationMembership {
		mem, err := svc.CreateComputeAllocationMembership(bg, &models.ComputeAllocationMembership{ComputeAllocationID: alloc.ID, UserID: userID,
			ResourceLimits: sets[2]})
		m.must("create membership", err)
		if len(mem.ResourceLimits) != 0 {
			t.Errorf("member starts with limits %v, want none", mem.ResourceLimits)
		}
		return mem
	}
	m1, m2 := newMember(u1), newMember(u2)
	m.expectAssoc("member create", account, user1, rootQoS, nil)
	m.expectAssoc("member create", account, user2, rootQoS, nil)

	// The allocation has no QoS yet.
	_, err = qosSvc.SetMembershipQoS(bg, m1.ID, []string{"undefined-qos"})
	m.rejected("undefined member qos", err)
	_, err = qosSvc.SetAllocationQoS(bg, alloc.ID, []string{qa, qa})
	m.rejected("repeated allocation qos", err)
	_, err = qosSvc.SetMembershipQoS(bg, m1.ID, []string{qa})
	m.must("member own qos, allocation none", err)
	m.expectAssoc("member own qos, allocation none", account, user1, []string{qa}, nil)
	_, err = qosSvc.SetMembershipQoS(bg, m1.ID, nil)
	m.rejected("member qos clear while allocation has none", err)
	m.expectAssoc("after rejected clear", account, user1, []string{qa}, nil)
	_, err = svc.SetComputeAllocationMembershipResourceLimits(bg, m2.ID, sets[3])
	m.must("member 2 limits", err)
	m.expectAssoc("member 2 own limits", account, user2, rootQoS, sets[3])
	m.rejected("delete qos a member grants", qosSvc.DeleteQoS(bg, cluster.ID, defs[qa].ID))

	// Every combination of allocation QoS, member QoS, allocation limits and member limits,
	// in order and then shuffled so each state is reached from many others.
	allocQoS := [][]string{{qa}, {qa, qb}, {qb}, {qb, qa, qc}}
	memberQoS := [][]string{nil, {qa}, {qb}, {qc, qa}}
	type state struct{ aq, mq, al, ml int }
	var states []state
	for aq := range allocQoS {
		for mq := range memberQoS {
			for al := range sets {
				for ml := range sets {
					states = append(states, state{aq, mq, al, ml})
				}
			}
		}
	}
	shuffled := slices.Clone(states)
	rand.New(rand.NewSource(1)).Shuffle(len(shuffled), func(i, j int) { shuffled[i], shuffled[j] = shuffled[j], shuffled[i] })
	cur := state{-1, 1, 0, 0}
	var wantMember []string
	for n, s := range append(states, shuffled...) {
		what := fmt.Sprintf("step %d %+v", n, s)
		// Setters run in a rotating order so no level always writes last.
		ops := []func(){
			func() {
				if s.aq != cur.aq {
					_, err := qosSvc.SetAllocationQoS(bg, alloc.ID, allocQoS[s.aq])
					m.must(what+" allocation qos", err)
				}
			},
			func() {
				if s.mq != cur.mq {
					_, err := qosSvc.SetMembershipQoS(bg, m1.ID, memberQoS[s.mq])
					m.must(what+" member qos", err)
				}
			},
			func() {
				if s.al != cur.al {
					_, err := svc.SetComputeAllocationResourceLimits(bg, alloc.ID, sets[s.al])
					m.must(what+" allocation limits", err)
				}
			},
			func() {
				if s.ml != cur.ml {
					_, err := svc.SetComputeAllocationMembershipResourceLimits(bg, m1.ID, sets[s.ml])
					m.must(what+" member limits", err)
				}
			},
		}
		for i := range ops {
			ops[(i+n)%len(ops)]()
		}
		cur = s

		wantMember = memberQoS[s.mq]
		if wantMember == nil {
			wantMember = allocQoS[s.aq]
		}
		m.expectAssoc(what+" account", account, "", allocQoS[s.aq], sets[s.al])
		m.expectAssoc(what+" member", account, user1, wantMember, sets[s.ml], sets[s.al])
		m.expectAssoc(what+" other member", account, user2, allocQoS[s.aq], sets[3], sets[s.al])

		gotAlloc, err := svc.GetComputeAllocation(bg, alloc.ID)
		m.must("get allocation", err)
		grants, err := qosSvc.AllocationGrants(bg, alloc.ID)
		m.must("get qos grants", err)
		rows, err := svc.ListMembersForAllocation(bg, alloc.ID)
		m.must("list members", err)
		for _, r := range rows {
			own := grants.Members[r.ID]
			if r.ID == m1.ID && (sortedQoS(own) != sortedQoS(memberQoS[s.mq]) || (own == nil) != (memberQoS[s.mq] == nil) || limitStrings(tres(r.ResourceLimits)) != limitStrings(tres(sets[s.ml]))) {
				t.Errorf("%s: member read back qos %v limits %v", what, own, r.ResourceLimits)
			}
		}
		if sortedQoS(grants.QoS) != sortedQoS(allocQoS[s.aq]) || limitStrings(tres(gotAlloc.ResourceLimits)) != limitStrings(tres(sets[s.al])) {
			t.Errorf("%s: allocation read back qos %v limits %v", what, grants.QoS, gotAlloc.ResourceLimits)
		}
		if t.Failed() && m.checks > 40 {
			t.Fatalf("stopping after first failing state")
		}
	}

	// A sweep changes nothing, and leaves a member SLURM drifted on as a conflict.
	sub.reconcile(bg)
	m.expectAssoc("after sweep", account, user1, wantMember, sets[cur.ml], sets[cur.al])
	m.expectAssoc("after sweep", account, user2, allocQoS[cur.aq], sets[3], sets[cur.al])
	drift := operations.Association{Cluster: matrixCluster, Account: account, User: user1, QoS: []string{qc}}
	drift.Limits.GrpTRES = []operations.TRES{{Type: "cpu", Count: 999}}
	if err := slurm.UpsertAssociation(drift); err != nil {
		t.Fatalf("drift: %v", err)
	}
	sub.reconcile(bg)
	if got := m.assoc(account, user1); got == nil || !slices.Equal(got.QoS, []string{qc}) {
		t.Errorf("sweep overwrote drift: %+v", got)
	}

	// Clears SLURM cannot apply, and deletes in use.
	_, err = qosSvc.SetAllocationQoS(bg, alloc.ID, nil)
	m.rejected("allocation qos clear", err)
	m.expectAssoc("after rejected allocation clear", account, "", allocQoS[cur.aq], sets[cur.al])
	m.rejected("delete qos an allocation grants", qosSvc.DeleteQoS(bg, cluster.ID, defs[allocQoS[cur.aq][0]].ID))

	// Deactivate and reactivate: associations go and come back with their QoS and limits.
	got, err := svc.GetComputeAllocation(bg, alloc.ID)
	m.must("get allocation", err)
	got.Status = models.INACTIVE
	m.must("deactivate", svc.UpdateComputeAllocation(bg, got))
	if a := m.assoc(account, user1); a != nil {
		t.Errorf("deactivated allocation keeps member association")
	}
	got.Status = models.ACTIVE
	m.must("reactivate", svc.UpdateComputeAllocation(bg, got))
	m.expectAssoc("reactivated account", account, "", allocQoS[cur.aq], sets[cur.al])
	m.expectAssoc("reactivated member", account, user1, wantMember, sets[cur.ml], sets[cur.al])
	m.expectAssoc("reactivated other member", account, user2, allocQoS[cur.aq], sets[3], sets[cur.al])

	// Delete a member and add it back: it starts clean.
	m.must("delete member", svc.DeleteComputeAllocationMembership(bg, m1.ID))
	if a := m.assoc(account, user1); a != nil {
		t.Errorf("deleted member keeps association")
	}
	m1 = newMember(u1)
	m.expectAssoc("re-added member", account, user1, allocQoS[cur.aq], nil, sets[cur.al])
	m.expectAssoc("other member untouched", account, user2, allocQoS[cur.aq], sets[3], sets[cur.al])

	// Delete the allocation: account and associations go; its QoS can then be deleted.
	m.must("delete allocation", svc.DeleteComputeAllocation(bg, alloc.ID))
	if a := m.assoc(account, user2); a != nil {
		t.Errorf("deleted allocation keeps member association")
	}
	for name, def := range defs {
		id := def.ID
		if name == qc {
			id = q.ID
		}
		m.must("delete qos "+name, qosSvc.DeleteQoS(bg, cluster.ID, id))
		if got, err := slurm.GetQoS(name); err != nil || got != nil {
			t.Errorf("deleted qos %s still in SLURM: %v, %v", name, got, err)
		}
	}
	c, err := svc.SetComputeClusterResourceLimits(bg, cluster.ID, nil)
	m.must("clear cluster limits", err)
	m.expectAssoc("cluster limits cleared", "root", "", nil, c.ResourceLimits)
	t.Logf("%d checks, %d retried deliveries", m.checks, m.retries)
}
