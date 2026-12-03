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
	"slices"
	"testing"

	"github.com/apache/airavata-custos/connectors/COmanage/Identity-Provisioner/internal/client"
	"github.com/apache/airavata-custos/pkg/models"
)

// accountHeldByPerson42 is a registry where person 42, Person100099, holds jdoe's account.
func accountHeldByPerson42() *mockRegistry {
	return &mockRegistry{
		account:           "jdoe",
		userGroup:         55,
		members:           []client.CoGroupMemberListOne{{Id: 12, CoGroupId: 55, Person: client.IdentifierParent{Type: "CO", Id: 42}, Member: true}},
		personIdentifiers: []client.IdentifierListOne{{Identifier: "Person100099", Type: "comanage_id"}},
	}
}

func comanageLink(id, personID string) models.UserIdentity {
	return models.UserIdentity{ID: id, UserID: "user-1", Source: comanageIdentitySource, ExternalID: personID}
}

// Make sure a merged user is linked to the person holding their account, and to no other person.
func TestLinkUserToAccountPerson_LinksThePersonHoldingTheAccount(t *testing.T) {
	for name, tc := range map[string]struct {
		links       []models.UserIdentity
		wantDeleted []string
	}{
		"another person only": {[]models.UserIdentity{comanageLink("ui-own", "Person200")}, []string{"ui-own"}},
		"both persons":        {[]models.UserIdentity{comanageLink("ui-own", "Person200"), comanageLink("ui-moved", "Person100099")}, []string{"ui-own"}},
		"no person":           {nil, nil},
	} {
		t.Run(name, func(t *testing.T) {
			srv := mockComanageServer(t, accountHeldByPerson42())
			defer srv.Close()
			core := &fakeCore{identities: tc.links}

			cu := &models.ComputeClusterUser{ID: "ccu-1", UserID: "user-1", LocalUsername: "jdoe"}
			if err := newOrchestratorForTest(t, srv, core, "").LinkUserToAccountPerson(context.Background(), cu); err != nil {
				t.Fatalf("LinkUserToAccountPerson: %v", err)
			}

			if !slices.Equal(core.deletedIdentities, tc.wantDeleted) {
				t.Errorf("deleted %v, want %v", core.deletedIdentities, tc.wantDeleted)
			}
			if core.writtenIdentity == nil || core.writtenIdentity.ExternalID != "Person100099" {
				t.Errorf("written link %+v, want Person100099", core.writtenIdentity)
			}
			if !hasAudit(core, "ComanagePersonLinked") {
				t.Error("no ComanagePersonLinked audit event")
			}
		})
	}
}

// Make sure a user already linked to the account's person alone, or an account the registry does not hold, changes nothing.
func TestLinkUserToAccountPerson_ChangesNothingWhenLinkedOrUnprovisioned(t *testing.T) {
	for name, reg := range map[string]*mockRegistry{
		"already linked":          accountHeldByPerson42(),
		"account not in registry": {},
	} {
		t.Run(name, func(t *testing.T) {
			srv := mockComanageServer(t, reg)
			defer srv.Close()
			core := &fakeCore{identities: []models.UserIdentity{comanageLink("ui-own", "Person100099")}}

			cu := &models.ComputeClusterUser{ID: "ccu-1", UserID: "user-1", LocalUsername: "jdoe"}
			if err := newOrchestratorForTest(t, srv, core, "").LinkUserToAccountPerson(context.Background(), cu); err != nil {
				t.Fatalf("LinkUserToAccountPerson: %v", err)
			}

			if len(core.deletedIdentities) != 0 || core.writtenIdentity != nil || len(core.auditEvents) != 0 {
				t.Errorf("deleted %v, wrote %+v, audited %d; want no change", core.deletedIdentities, core.writtenIdentity, len(core.auditEvents))
			}
		})
	}
}
