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

// Conflict checks around SLURM association writes: a write pauses its delivery when SLURM changed what this connector last applied.

package subscribers

import (
	"cmp"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/applied"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// assocProps lists an association's limits by property name, such as "GrpTRES gres/gpu".
func assocProps(a client.Association) map[string]string {
	p := map[string]string{}
	for limit, list := range map[string][]client.TRES{"GrpTRES": a.Limits.GrpTRES, "GrpTRESMins": a.Limits.GrpTRESMins} {
		for _, t := range list {
			p[limit+" "+strings.TrimSuffix(t.Type+"/"+t.Name, "/")] = strconv.FormatFloat(t.Count, 'f', -1, 64)
		}
	}
	return p
}

// errConflictHeld means another delivery, or the sweep's event, already paused the association's conflict for an admin.
var errConflictHeld = errors.New("conflict already paused for an admin")

// pausedConflicts gathers the conflicts of several writes, so that one does not keep the others from being written.
type pausedConflicts struct {
	diffs models.ConflictDiffs
	held  bool
}

// add gathers err and reports whether it was a conflict, paused by this delivery or already held.
func (p *pausedConflicts) add(err error) bool {
	if conflict, ok := errors.AsType[*events.ConflictError](err); ok {
		p.diffs = append(p.diffs, conflict.Diffs...)
		return true
	}
	held := errors.Is(err, errConflictHeld)
	p.held = p.held || held
	return held
}

// err pauses the delivery on the conflicts it owns, else is errConflictHeld if others hold some.
func (p *pausedConflicts) err() error {
	if len(p.diffs) > 0 {
		return &events.ConflictError{Diffs: p.diffs}
	}
	if p.held {
		return errConflictHeld
	}
	return nil
}

// checkDrift fails when SLURM changed assoc since Custos last applied it, unless an admin resolved that change for
// Custos. An association Custos never applied, or missing from SLURM, has no conflict. The delivery that claims the
// conflict gets a *events.ConflictError. Anyone else gets errConflictHeld, as does the sweep, whose claim publishes a
// membership conflict event.
func (a *AssociationSubscriber) checkDrift(ctx context.Context, assoc client.Association, membershipID string) error {
	if a.AppliedStore == nil {
		return nil
	}
	lastApplied, err := a.AppliedStore.Association(ctx, assoc.Cluster, assoc.Account, assoc.User)
	if err != nil {
		return fmt.Errorf("get applied association: %w", err)
	}
	if lastApplied == nil {
		return nil
	}
	current, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: assoc.Cluster, Account: assoc.Account, User: assoc.User})
	if err != nil {
		return fmt.Errorf("list association: %w", err)
	}
	i := slices.IndexFunc(current, func(c client.Association) bool { return keyOf(c) == keyOf(assoc) })
	if i < 0 {
		return nil
	}
	live, want := assocProps(current[i]), assocProps(assoc)
	properties := maps.Clone(live)
	maps.Copy(properties, want)
	// The association's name leads each property, so a resolution binds to the associations the admin saw.
	prefix := assoc.Cluster + "/" + assoc.Account + "/" + assoc.User + " "
	var diffs models.ConflictDiffs
	for _, property := range slices.Sorted(maps.Keys(properties)) {
		if live[property] != lastApplied[property] && live[property] != want[property] {
			diffs = append(diffs, models.ConflictDiff{Property: prefix + property, Custos: want[property], Endpoint: live[property]})
		}
	}
	if len(diffs) == 0 {
		return nil
	}
	switch events.ConflictResolutionFor(ctx, diffs) {
	case models.CustosWins:
		return nil
	case models.EndpointWins:
		// Custos keeps no limit it could take from SLURM, so it cannot adopt one.
		return fmt.Errorf("only Custos can win a SLURM limit: %w", &events.ConflictError{Diffs: diffs})
	}
	by := cmp.Or(events.DeliveryID(ctx), applied.Sweep)
	var publish func(*sql.Tx) error
	if by == applied.Sweep {
		publish = func(tx *sql.Tx) error { return a.eventBus.Publish(ctx, tx, membershipConflictEvent, membershipID) }
	}
	owner, err := a.AppliedStore.RaiseConflict(ctx, assoc.Cluster, assoc.Account, assoc.User, by, publish)
	if err != nil {
		return fmt.Errorf("raise conflict: %w", err)
	}
	if !owner {
		return errConflictHeld
	}
	slog.WarnContext(ctx, "SLURM changed an association since Custos wrote it, paused for an admin",
		"cluster", assoc.Cluster, "account", assoc.Account, "user", assoc.User)
	if publish != nil {
		return errConflictHeld
	}
	return &events.ConflictError{Diffs: diffs}
}

// recordApplied records assoc, now held by SLURM, as what Custos last wrote, clearing its raised conflict unless keepHeld and a delivery holds it.
func (a *AssociationSubscriber) recordApplied(ctx context.Context, assoc client.Association, keepHeld bool) error {
	if a.AppliedStore == nil {
		return nil
	}
	return a.AppliedStore.SetAssociation(ctx, assoc.Cluster, assoc.Account, assoc.User, assocProps(assoc), keepHeld)
}

// membershipConflictEvent carries a membership ID whose association the sweep found changed in SLURM; its delivery pauses for an admin.
const membershipConflictEvent events.EventType = "slurm_association::conflict"

// handleMembershipConflict rewrites the membership's association as its update event does, pausing again until an admin resolves the conflict.
func (a *AssociationSubscriber) handleMembershipConflict(ctx context.Context, _ events.Event, payload any) error {
	raw, _ := payload.(json.RawMessage)
	var membershipID string
	if err := json.Unmarshal(raw, &membershipID); err != nil {
		return fmt.Errorf("%w: decode payload: %v", events.ErrPermanent, err)
	}
	return a.handleComputeAllocationMembershipUpdated(ctx, models.ComputeAllocationMembership{ID: membershipID})
}
