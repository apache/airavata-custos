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
	"fmt"

	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/models"
)

// LinkUserToAccountPerson makes the person holding the cluster account the user's only registry person.
// The account's uid is that person's uidnumber, so the account keeps its uid when a merge gives it to another user.
func (o *Orchestrator) LinkUserToAccountPerson(ctx context.Context, cu *models.ComputeClusterUser) error {
	ctx, span := tracing.Start(ctx, "comanage.link_user_to_account_person")
	defer span.End()

	personID, _, err := o.findAccountPerson(cu.LocalUsername)
	if err != nil || personID == "" {
		return err
	}
	idents, err := o.core.ListUserIdentitiesForUser(ctx, cu.UserID)
	if err != nil {
		return fmt.Errorf("list user identities: %w", err)
	}
	linked, changed := false, false
	for _, id := range idents {
		switch {
		case id.Source != comanageIdentitySource:
		case id.ExternalID == personID:
			linked = true
		default:
			if err := o.core.DeleteUserIdentity(ctx, id.ID); err != nil {
				return fmt.Errorf("delete registry person link: %w", err)
			}
			changed = true
		}
	}
	if linked && !changed {
		return nil
	}
	if !linked {
		if _, err := o.core.CreateUserIdentity(ctx, &models.UserIdentity{UserID: cu.UserID, Source: comanageIdentitySource, ExternalID: personID}); err != nil {
			return fmt.Errorf("store registry person: %w", err)
		}
	}
	o.audit(ctx, cu, "ComanagePersonLinked", fmt.Sprintf("comanage_id=%s username=%s", personID, cu.LocalUsername))
	return nil
}

// findAccountPerson returns the identifier of the person holding this username's account and the account's
// primary group, which provisioning names after the username and makes the person a member of; zero values if none.
func (o *Orchestrator) findAccountPerson(username string) (personID string, groupID int, err error) {
	if groupID, err = o.c.FindCoGroupByName(username); err != nil {
		return "", 0, fmt.Errorf("find primary group: %w", err)
	}
	if groupID == 0 {
		return "", 0, nil
	}
	members, err := o.c.ListCoGroupMembers(groupID)
	if err != nil {
		return "", 0, fmt.Errorf("list primary group members: %w", err)
	}
	for _, m := range members {
		if m.Member {
			if personID, err = o.c.FindIdentifierValueOnPerson(m.Person.Id, o.c.Config().PersonIDType); err != nil {
				return "", 0, fmt.Errorf("find person identifier: %w", err)
			}
			break
		}
	}
	return personID, groupID, nil
}
