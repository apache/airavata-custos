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

// Make sure a merged user's link to another person is replaced by a link to the person holding the account.
func TestLinkUserToAccountPerson_LinksThePersonHoldingTheAccount(t *testing.T) {
	srv := mockComanageServer(t, accountHeldByPerson42())
	defer srv.Close()
	core := &fakeCore{identities: []models.UserIdentity{comanageLink("ui-own", "Person200")}}

	cu := &models.ComputeClusterUser{ID: "ccu-1", UserID: "user-1", LocalUsername: "jdoe"}
	if err := newOrchestratorForTest(t, srv, core, "").LinkUserToAccountPerson(context.Background(), cu); err != nil {
		t.Fatalf("LinkUserToAccountPerson: %v", err)
	}

	if !slices.Equal(core.deletedIdentities, []string{"ui-own"}) {
		t.Errorf("deleted %v, want [ui-own]", core.deletedIdentities)
	}
	if core.writtenIdentity == nil || core.writtenIdentity.ExternalID != "Person100099" {
		t.Errorf("written link %+v, want Person100099", core.writtenIdentity)
	}
}

// Make sure a merged user holding both persons' links keeps only the link to the person holding the account.
func TestLinkUserToAccountPerson_KeepsTheLinkToThePersonHoldingTheAccount(t *testing.T) {
	srv := mockComanageServer(t, accountHeldByPerson42())
	defer srv.Close()
	core := &fakeCore{identities: []models.UserIdentity{comanageLink("ui-own", "Person200"), comanageLink("ui-moved", "Person100099")}}

	cu := &models.ComputeClusterUser{ID: "ccu-1", UserID: "user-1", LocalUsername: "jdoe"}
	if err := newOrchestratorForTest(t, srv, core, "").LinkUserToAccountPerson(context.Background(), cu); err != nil {
		t.Fatalf("LinkUserToAccountPerson: %v", err)
	}

	if !slices.Equal(core.deletedIdentities, []string{"ui-own"}) {
		t.Errorf("deleted %v, want [ui-own]", core.deletedIdentities)
	}
	if core.writtenIdentity != nil {
		t.Errorf("written link %+v, want none", core.writtenIdentity)
	}
}
