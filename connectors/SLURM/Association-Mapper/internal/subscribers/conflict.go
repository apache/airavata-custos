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

// Conflict checks around SLURM writes. A write goes ahead while SLURM still
// holds what this connector last applied to the target; otherwise the
// delivery pauses with the diffs until an admin re-checks or overrides.

package subscribers

import (
	"context"
	"fmt"
	"maps"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// props are the values Custos writes to one SLURM object, by property name. An empty value means unset.
type props map[string]string

func tresKey(t client.TRES) string {
	if t.Name == "" {
		return t.Type
	}
	return t.Type + "/" + t.Name
}

// addTRESProps adds one property per TRES. A -1 count clears the limit, so it reads as unset.
func addTRESProps(p props, limit string, list []client.TRES) {
	for _, t := range list {
		value := ""
		if t.Count >= 0 {
			value = strconv.FormatFloat(t.Count, 'f', -1, 64)
		}
		p[limit+" "+tresKey(t)] = value
	}
}

func numProp(n *int64) string {
	if n == nil {
		return ""
	}
	return strconv.FormatInt(*n, 10)
}

// assocProps leaves out an empty QoS list, which a write leaves to SLURM's inheritance.
func assocProps(a client.Association) props {
	p := props{}
	if len(a.QoS) > 0 {
		p["QoS"] = strings.Join(slices.Sorted(slices.Values(a.QoS)), ", ")
	}
	addTRESProps(p, "GrpTRES", a.Limits.GrpTRES)
	addTRESProps(p, "GrpTRESMins", a.Limits.GrpTRESMins)
	addTRESProps(p, "MaxTRESPerJob", a.Limits.MaxTRESPerJob)
	return p
}

func qosProps(q client.QoS) props {
	p := props{
		"Priority":       strconv.FormatInt(q.Priority, 10),
		"MaxWall":        numProp(q.MaxWallPerJob),
		"MaxJobsPerUser": numProp(q.MaxJobsPerUser),
	}
	addTRESProps(p, "GrpTRES", q.GrpTRES)
	addTRESProps(p, "GrpTRESMins", q.GrpTRESMins)
	addTRESProps(p, "MaxTRESPerJob", q.MaxTRESPerJob)
	addTRESProps(p, "MaxTRESPerUser", q.MaxTRESPerUser)
	return p
}

func assocTarget(a client.Association) string {
	return path.Join("association", a.Cluster, a.Account, a.User)
}

func qosTarget(name string) string {
	return "qos/" + name
}

// liveAssociation reads the association SLURM has under want's key, or nil when it has none.
func (a *AssociationSubscriber) liveAssociation(want client.Association) (*client.Association, error) {
	assocs, err := a.slurmClient.ListAssociations(client.AssocFilter{Account: want.Account, User: want.User, Cluster: want.Cluster})
	if err != nil {
		return nil, fmt.Errorf("list associations: %w", err)
	}
	i := slices.IndexFunc(assocs, func(x client.Association) bool { return keyOf(x) == keyOf(want) })
	if i < 0 {
		return nil, nil
	}
	return &assocs[i], nil
}

// parentMaxTRESPerJob returns the MaxTRESPerJob of live's parent, which SLURM also reads back on live where live sets none.
func (a *AssociationSubscriber) parentMaxTRESPerJob(live client.Association) ([]client.TRES, error) {
	parent := client.Association{Cluster: live.Cluster, Account: live.Account}
	if live.User == "" {
		parent.Account = live.ParentAccount
	}
	if parent.Account == "" {
		return nil, nil
	}
	p, err := a.liveAssociation(parent)
	if err != nil || p == nil {
		return nil, err
	}
	return p.Limits.MaxTRESPerJob, nil
}

// applyChecked runs write when SLURM has no changes of its own to desired's
// properties, then records desired as applied. live is nil when SLURM has no
// such object yet. inherited is what live reads back from its parent. tres is
// every TRES desired writes; cleared ones are ignored.
func (a *AssociationSubscriber) applyChecked(ctx context.Context, target string, live, inherited, desired props, tres []client.TRES, write func() error) error {
	applied, err := a.coreService.GetConnectorAppliedState(ctx, a.name, target)
	if err != nil {
		return fmt.Errorf("get applied state: %w", err)
	}
	diffs, err := a.unknownTRES(tres)
	if err != nil {
		return err
	}
	if !events.ConflictOverridden(ctx) {
		diffs = append(diffs, drift(live, inherited, applied, desired)...)
	}
	if len(diffs) > 0 {
		return &events.ConflictError{Diffs: diffs}
	}
	if err := write(); err != nil {
		return err
	}
	state := props{}
	maps.Copy(state, applied)
	maps.Copy(state, desired)
	// A property desired leaves out and SLURM does not hold is unset on both sides, as after a clear whose record was lost.
	for property := range applied {
		if _, wanted := desired[property]; !wanted && (live[property] == "" || live[property] == inherited[property]) {
			state[property] = ""
		}
	}
	return a.coreService.SetConnectorAppliedState(ctx, a.name, target, state)
}

// applyAssociation writes assoc once live, SLURM's record of it or nil, has no drift.
// The write carries over limits set outside Custos, since slurmrestd replaces the whole list.
func (a *AssociationSubscriber) applyAssociation(ctx context.Context, assoc client.Association, live *client.Association, write func(client.Association) error) error {
	var liveProps props
	inherited := props{}
	payload := assoc
	if live != nil {
		liveProps = assocProps(*live)
		parentMax, err := a.parentMaxTRESPerJob(*live)
		if err != nil {
			return err
		}
		addTRESProps(inherited, "MaxTRESPerJob", parentMax)
		// A limit read back from the parent is not carried over, or it would become live's own.
		ownMax := slices.DeleteFunc(slices.Clone(live.Limits.MaxTRESPerJob), func(t client.TRES) bool { return slices.Contains(parentMax, t) })
		payload.Limits.GrpTRES = client.WithTRESSetOutside(live.Limits.GrpTRES, assoc.Limits.GrpTRES)
		payload.Limits.GrpTRESMins = client.WithTRESSetOutside(live.Limits.GrpTRESMins, assoc.Limits.GrpTRESMins)
		payload.Limits.MaxTRESPerJob = client.WithTRESSetOutside(ownMax, assoc.Limits.MaxTRESPerJob)
	}
	tres := slices.Concat(assoc.Limits.GrpTRES, assoc.Limits.GrpTRESMins, assoc.Limits.MaxTRESPerJob)
	return a.applyChecked(ctx, assocTarget(assoc), liveProps, inherited, assocProps(assoc), tres, func() error { return write(payload) })
}

// drift lists desired's properties SLURM changed: each Custos applied before and SLURM no longer holds.
// An object with no applied record has none, so its first write takes it over.
// A missing object has none either, so Custos recreates what it removed.
func drift(live, inherited, applied, desired props) models.ConflictDiffs {
	if live == nil || applied == nil {
		return nil
	}
	var diffs models.ConflictDiffs
	for _, property := range slices.Sorted(maps.Keys(desired)) {
		want, got := desired[property], live[property]
		last, appliedBefore := applied[property]
		// A value read back from the parent is not the object's own, unless Custos wants or applied that value.
		if got != want && got != last && got == inherited[property] {
			got = ""
		}
		if got == want || got == last || !appliedBefore {
			continue
		}
		kind := models.ConflictDiffers
		switch {
		case want == "":
			kind = models.ConflictOnlyOnEndpoint
		case got == "":
			kind = models.ConflictMissingOnEndpoint
		}
		diffs = append(diffs, models.ConflictDiff{Property: property, Custos: want, Endpoint: got, Kind: kind})
	}
	return diffs
}

// unknownTRES lists the TRES types SLURM does not know. They come from
// slurm.conf, so an override cannot fix them.
func (a *AssociationSubscriber) unknownTRES(tres []client.TRES) (models.ConflictDiffs, error) {
	var wanted []string
	for _, t := range tres {
		if t.Count >= 0 && !slices.Contains(wanted, tresKey(t)) {
			wanted = append(wanted, tresKey(t))
		}
	}
	if len(wanted) == 0 {
		return nil, nil
	}
	known, err := a.slurmClient.ListTRES()
	if err != nil {
		return nil, fmt.Errorf("list SLURM TRES: %w", err)
	}
	var diffs models.ConflictDiffs
	for _, key := range wanted {
		if !slices.ContainsFunc(known, func(t client.TRES) bool { return tresKey(t) == key }) {
			diffs = append(diffs, models.ConflictDiff{Property: "TRES type", Custos: key, Kind: models.ConflictMissingOnEndpoint, Ephemeral: true})
		}
	}
	return diffs, nil
}
