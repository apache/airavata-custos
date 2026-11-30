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
	"fmt"

	"github.com/apache/airavata-custos/pkg/models"
)

// ChangeClusterAccountStatus sets the registry status of a cluster account from its user's status.
// It writes nothing when no person holds the account or the status already matches.
func (o *Orchestrator) ChangeClusterAccountStatus(ctx context.Context, cu *models.ComputeClusterUser) error {
	user, err := o.core.GetUser(ctx, cu.UserID)
	if err != nil {
		return fmt.Errorf("get Custos user: %w", err)
	}
	personID, _, err := o.findAccountPerson(cu.LocalUsername)
	if err != nil || personID == "" {
		return err
	}
	composite, err := o.c.GetPersonComposite(personID)
	if err != nil {
		return fmt.Errorf("get composite of %s: %w", personID, err)
	}
	status := unixAccountStatus(user.Status)
	body, changed, err := changeAccountStatus(composite, o.c.Config().UnixClusterID, cu.LocalUsername, status)
	if err != nil || !changed {
		return err
	}
	if err := o.updatePerson(ctx, personID, body); err != nil {
		return fmt.Errorf("change account status: %w", err)
	}
	o.audit(ctx, cu, "ComanageClusterAccountStatusChanged", fmt.Sprintf("comanage_id=%s username=%s status=%s", personID, cu.LocalUsername, status))
	return nil
}

// changeAccountStatus sets the status of this username's account on this unix cluster in the person's record and reports whether it changed.
func changeAccountStatus(composite json.RawMessage, unixClusterID int, username, status string) ([]byte, bool, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal(composite, &top); err != nil {
		return nil, false, fmt.Errorf("decode composite: %w", err)
	}
	var accounts []map[string]json.RawMessage
	if raw, ok := top["UnixClusterAccount"]; ok {
		if err := json.Unmarshal(raw, &accounts); err != nil {
			return nil, false, fmt.Errorf("decode UnixClusterAccount array: %w", err)
		}
	}
	statusJSON, _ := json.Marshal(status)
	changed := false
	for _, account := range accounts {
		var name string
		var clusterID int
		if json.Unmarshal(account["username"], &name) == nil && name == username &&
			json.Unmarshal(account["unix_cluster_id"], &clusterID) == nil && clusterID == unixClusterID &&
			string(account["status"]) != string(statusJSON) {
			account["status"] = statusJSON
			changed = true
		}
	}
	if !changed {
		return nil, false, nil
	}
	accountsJSON, err := json.Marshal(accounts)
	if err != nil {
		return nil, false, fmt.Errorf("encode UnixClusterAccount array: %w", err)
	}
	top["UnixClusterAccount"] = accountsJSON
	out, err := json.Marshal(top)
	if err != nil {
		return nil, false, fmt.Errorf("encode composite: %w", err)
	}
	return out, true, nil
}
