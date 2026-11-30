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

package operations

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/apache/airavata-custos/pkg/models"
)

// Make sure only a status that differs is written, and only to the account of this username.
func TestChangeClusterAccountStatus_WritesOnlyAChangedStatusOfThisAccount(t *testing.T) {
	for _, tc := range []struct {
		name       string
		userStatus models.UserStatus
		username   string
		want       string // status written, "" = no write
	}{
		{"inactive user", models.UserInactive, "jdoe", "S"},
		{"active user", models.UserActive, "jdoe", ""},
		{"account held by no person", models.UserInactive, "jsmith", ""},
	} {
		reg := accountHeldByPerson42()
		srv := mockComanageServer(t, reg)
		core := adminCore()
		core.user.Status = tc.userStatus
		cu := &models.ComputeClusterUser{ID: "ccu-1", UserID: "user-1", LocalUsername: tc.username}
		if err := newOrchestratorForTest(t, srv, core, "").ChangeClusterAccountStatus(context.Background(), cu); err != nil {
			t.Fatalf("%s: ChangeClusterAccountStatus: %v", tc.name, err)
		}
		srv.Close()

		if tc.want == "" {
			if len(reg.put) != 0 || len(core.auditEvents) != 0 {
				t.Errorf("%s: expected no write, got %d updates and %d audit events", tc.name, len(reg.put), len(core.auditEvents))
			}
			continue
		}
		if len(reg.put) != 1 {
			t.Fatalf("%s: expected one person update, got %d", tc.name, len(reg.put))
		}
		var sent struct {
			UnixClusterAccount []struct{ Username, Status string }
			Identifier         []json.RawMessage
		}
		if err := json.Unmarshal(reg.put[0], &sent); err != nil {
			t.Fatalf("%s: decode update: %v", tc.name, err)
		}
		if len(sent.UnixClusterAccount) != 1 || sent.UnixClusterAccount[0].Status != tc.want || len(sent.Identifier) != 3 {
			t.Errorf("%s: sent %s, want status %s with the rest of the record kept", tc.name, reg.put[0], tc.want)
		}
		if !hasAudit(core, "ComanageClusterAccountStatusChanged") {
			t.Errorf("%s: no ComanageClusterAccountStatusChanged audit event", tc.name)
		}
	}
}

// Make sure an account with the same username on another unix cluster keeps its status.
func TestChangeAccountStatus_KeepsTheAccountOnAnotherUnixCluster(t *testing.T) {
	composite := json.RawMessage(`{"UnixClusterAccount":[{"unix_cluster_id":2,"username":"jdoe","status":"A"}]}`)
	if _, changed, err := changeAccountStatus(composite, 1, "jdoe", "S"); err != nil || changed {
		t.Fatalf("changed=%v err=%v, want no change", changed, err)
	}
}
