// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License. You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied. See the License for the
// specific language governing permissions and limitations
// under the License.

package projects

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// newHandlers serves projects one, whose account p1 has QoS normal and reservation course, and two.
// It also returns the bodies written to SLURM.
func newHandlers(t *testing.T) (*handlers, *[]string) {
	writes := &[]string{}
	slurm := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodPost {
			body, _ := io.ReadAll(r.Body)
			*writes = append(*writes, string(body))
			_, _ = io.WriteString(w, `{}`)
			return
		}
		_, _ = io.WriteString(w, map[string]string{
			"/slurmdb/v0.0.43/qos": `{"meta":{"slurm":{"cluster":"c"}},"qos":[{"name":"normal"},{"name":"high"}]}`,
			"/slurm/v0.0.43/reservations/": `{"reservations":[
				{"name":"course","accounts":"other,p1"},
				{"name":"workshop","accounts":"other"},
				{"name":"by-user","users":"alice"},
				{"name":"by-both","accounts":"other","users":"alice"},
				{"name":"by-group","accounts":"other","groups":"staff"},
				{"name":"deny","accounts":"-other"}]}`,
			"/slurmdb/v0.0.43/associations": `{"associations":[
				{"account":"p1","cluster":"c","user":"","qos":["normal"],
				 "max":{"tres":{"group":{"minutes":[{"type":"billing","count":60}]}}}},
				{"account":"p1","cluster":"c","user":"alice","qos":["high"]},
				{"account":"p2","cluster":"c","user":""}]}`,
		}[r.URL.Path])
	}))
	t.Cleanup(slurm.Close)
	core := &service.CoreServiceMock{
		GetComputeClusterByNameFunc: func(context.Context, string) (*models.ComputeCluster, error) {
			return &models.ComputeCluster{}, nil
		},
		ListComputeAllocationsByClusterFunc: func(context.Context, string) ([]models.ComputeAllocation, error) {
			return []models.ComputeAllocation{
				{ProjectID: "one", Name: "P1", Status: models.ComputeAllocationInactive},
				{ProjectID: "one", Name: "P1", Status: models.ComputeAllocationActive},
				{ProjectID: "two", Name: "P2", Status: models.ComputeAllocationActive},
				{ProjectID: "no-account", Name: "P3", Status: models.ComputeAllocationActive},
			}, nil
		},
		CreateAuditEventFunc: func(context.Context, *models.AuditEvent) (*models.AuditEvent, error) { return nil, nil },
	}
	return &handlers{&projectService{core: core, slurm: client.New(slurm.URL, "u", "t", "43")}}, writes
}

func TestListProjects(t *testing.T) {
	h, _ := newHandlers(t)
	w := httptest.NewRecorder()
	h.listProjects(w, httptest.NewRequest("GET", "/", nil))
	want := `[{"project_id":"one","name":"P1","qos":[{"name":"normal","assigned":true},{"name":"high","assigned":false}],"reservations":[{"name":"course","assigned":true},{"name":"workshop","assigned":false}]},` +
		`{"project_id":"two","name":"P2","qos":[{"name":"normal","assigned":false},{"name":"high","assigned":false}],"reservations":[{"name":"course","assigned":false},{"name":"workshop","assigned":false}]}]`
	if got := strings.TrimSpace(w.Body.String()); got != want {
		t.Fatalf("got  %s\nwant %s", got, want)
	}
}

func TestUpdateProject(t *testing.T) {
	for _, c := range []struct {
		name, body string
		status     int
		writes     []string
	}{
		{"writes nothing unchanged", `{"qos":["normal"],"reservations":["course"]}`, 204, nil},
		{"keeps the limits", `{"qos":["high","normal"]}`, 204, []string{
			`{"associations":[{"account":"p1","cluster":"c","user":"","qos":["normal","high"],"max":{"tres":{"group":{"minutes":[{"type":"billing","count":60}]}}}}]}`}},
		{"swaps reservations", `{"reservations":["workshop"]}`, 204, []string{
			`{"accounts":["-p1"],"name":"course"}`, `{"accounts":["+p1"],"name":"workshop"}`}},
		{"clears the reservations", `{"reservations":[]}`, 204, []string{`{"accounts":["-p1"],"name":"course"}`}},
		{"refuses to clear the QoS", `{"qos":[]}`, 400, nil},
		{"refuses a user reservation", `{"reservations":["by-user"]}`, 400, nil},
		{"refuses an empty update", `{}`, 400, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, writes := newHandlers(t)
			w := httptest.NewRecorder()
			r := httptest.NewRequest("PUT", "/", strings.NewReader(c.body))
			r.SetPathValue("id", "one")
			h.updateProject(w, r)
			if w.Code != c.status || !slices.Equal(*writes, c.writes) {
				t.Fatalf("status %d %s, writes %q; want %d, %q", w.Code, w.Body, *writes, c.status, c.writes)
			}
		})
	}
}

func TestCreateReservation(t *testing.T) {
	for _, c := range []struct {
		name, reservation, flag, end string
		status                       int
		writes                       []string
	}{
		{"for the projects' accounts", "exam", "MAINT", "2027-01-01T02:00:00Z", 204, []string{
			`{"accounts":["p1","p2"],"end_time":1798768800,"flags":["MAINT"],"name":"exam","node_list":["c1","c2"],"start_time":1798761600}`}},
		{"refuses to overwrite one it does not offer", "by-user", "MAINT", "2027-01-01T02:00:00Z", 409, nil},
		{"refuses a name jobs cannot list", "a,b", "MAINT", "2027-01-01T02:00:00Z", 400, nil},
		{"refuses an unknown flag", "exam", "NOPE", "2027-01-01T02:00:00Z", 400, nil},
		{"refuses an empty timespan", "exam", "MAINT", "2027-01-01T00:00:00Z", 400, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			h, writes := newHandlers(t)
			w := httptest.NewRecorder()
			h.createReservation(w, httptest.NewRequest("POST", "/", strings.NewReader(
				`{"name":"`+c.reservation+`","project_ids":["one","two"],"nodes":["c1","c2"],"flags":["`+c.flag+`"],"start_time":"2027-01-01T00:00:00Z","end_time":"`+c.end+`"}`)))
			if w.Code != c.status || !slices.Equal(*writes, c.writes) {
				t.Fatalf("status %d %s, writes %q; want %d, %q", w.Code, w.Body, *writes, c.status, c.writes)
			}
		})
	}
}
