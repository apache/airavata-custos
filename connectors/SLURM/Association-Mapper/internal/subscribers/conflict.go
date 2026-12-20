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
	"github.com/apache/airavata-custos/pkg/service"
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

// checkDrift fails when SLURM changed assoc since Custos last applied it, unless an admin resolved that change for
// Custos. An association Custos never applied, or missing from SLURM, has no conflict. The delivery that claims the
// conflict gets a *events.ConflictError. Anyone else gets errConflictHeld, as does the sweep, whose claim publishes a
// membership conflict event.
func (a *AssociationSubscriber) checkDrift(ctx context.Context, assoc client.Association) error {
	if a.appliedStore == nil {
		return nil
	}
	lastApplied, err := a.appliedStore.Association(ctx, assoc.Cluster, assoc.Account, assoc.User)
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
	if membershipID, ok := sweepMembership(ctx); ok {
		publish = func(tx *sql.Tx) error { return a.eventBus.Publish(ctx, tx, membershipConflictEvent, membershipID) }
	}
	owner, err := a.appliedStore.RaiseConflict(ctx, assoc.Cluster, assoc.Account, assoc.User, by, publish)
	if err != nil {
		return fmt.Errorf("raise conflict: %w", err)
	}
	if !owner {
		if by != applied.Sweep {
			slog.InfoContext(ctx, "Association conflict already paused for an admin, leaving the write to its delivery",
				"cluster", assoc.Cluster, "account", assoc.Account, "user", assoc.User)
		}
		return errConflictHeld
	}
	slog.WarnContext(ctx, "SLURM changed an association since Custos wrote it, paused for an admin",
		"cluster", assoc.Cluster, "account", assoc.Account, "user", assoc.User)
	if publish != nil {
		return errConflictHeld
	}
	return &events.ConflictError{Diffs: diffs}
}

// upsertAssociation writes assoc, then records it as what Custos last wrote, clearing its raised conflict.
func (a *AssociationSubscriber) upsertAssociation(ctx context.Context, assoc client.Association) error {
	if err := a.slurmClient.UpsertAssociation(assoc); err != nil {
		return err
	}
	if a.appliedStore == nil {
		return nil
	}
	return a.appliedStore.SetAssociation(ctx, assoc.Cluster, assoc.Account, assoc.User, assocProps(assoc))
}

type sweepMembershipKey struct{}

// withSweepMembership marks ctx as the sweep writing a membership's associations.
func withSweepMembership(ctx context.Context, membershipID string) context.Context {
	return context.WithValue(ctx, sweepMembershipKey{}, membershipID)
}

func sweepMembership(ctx context.Context) (string, bool) {
	id, ok := ctx.Value(sweepMembershipKey{}).(string)
	return id, ok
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
	membership, err := a.coreService.GetComputeAllocationMembership(ctx, membershipID)
	if errors.Is(err, service.ErrNotFound) {
		return nil // A deleted membership has no association left to write.
	}
	if err != nil {
		return fmt.Errorf("get membership: %w", err)
	}
	return a.handleComputeAllocationMembershipUpdated(ctx, *membership)
}
