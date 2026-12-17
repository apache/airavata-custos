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

// Conflict checks around SLURM association writes: a write pauses its delivery when SLURM changed what this connector last applied.

package subscribers

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/limits"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
)

// assocProps lists an association's limits and QoS by property name, such as "GrpTRES gres/gpu".
func assocProps(a client.Association) map[string]string {
	p := map[string]string{}
	if len(a.QoS) > 0 {
		p["QoS"] = strings.Join(slices.Sorted(slices.Values(a.QoS)), ", ")
		if a.DefaultQoS != "" {
			p["QoS"] += " (default " + a.DefaultQoS + ")"
		}
	}
	for limit, list := range map[string][]client.TRES{"GrpTRES": a.Limits.GrpTRES, "GrpTRESMins": a.Limits.GrpTRESMins} {
		for _, t := range list {
			p[limit+" "+strings.TrimSuffix(t.Type+"/"+t.Name, "/")] = strconv.FormatFloat(t.Count, 'f', -1, 64)
		}
	}
	return p
}

// conflictPrefix names the association before each conflicting property, so a resolution binds to the associations the admin saw.
func conflictPrefix(a client.Association) string {
	return strings.TrimSuffix(a.Cluster+"/"+a.Account+"/"+a.User, "/") + " "
}

// upsertAssociation writes assoc, after prepare if set, unless SLURM changed it since Custos last applied it, then records it as applied. An association Custos never applied, or missing from SLURM, has no conflict.
func (a *AssociationSubscriber) upsertAssociation(ctx context.Context, assoc client.Association, sc limits.Scope, ownerID string, prepare func() error) error {
	applied, err := a.limits.AppliedAssociation(ctx, assoc.Cluster, assoc.Account, assoc.User)
	if err != nil {
		return fmt.Errorf("get applied association: %w", err)
	}
	current, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: assoc.Cluster, Account: assoc.Account, User: assoc.User})
	if err != nil {
		return fmt.Errorf("list association: %w", err)
	}
	i := slices.IndexFunc(current, func(c client.Association) bool { return keyOf(c) == keyOf(assoc) })
	if applied != nil && i >= 0 {
		live, want := assocProps(current[i]), assocProps(assoc)
		if applied["QoS"] == "" {
			delete(live, "QoS") // SLURM's QoS is Custos's only once it wrote a QoS grant.
		}
		properties := maps.Clone(live)
		maps.Copy(properties, want)
		var diffs models.ConflictDiffs
		for _, property := range slices.Sorted(maps.Keys(properties)) {
			if live[property] != applied[property] && live[property] != want[property] {
				diffs = append(diffs, models.ConflictDiff{Property: conflictPrefix(assoc) + property, Custos: want[property], Endpoint: live[property]})
			}
		}
		if len(diffs) > 0 {
			switch events.ConflictResolutionFor(ctx, diffs) {
			case models.CustosWins:
			case models.EndpointWins:
				if assoc, err = a.adoptEndpoint(ctx, assoc, current[i], sc, ownerID, diffs); err != nil {
					return err
				}
			default:
				return &events.ConflictError{Diffs: diffs}
			}
		}
	}
	if prepare != nil {
		if err := prepare(); err != nil {
			return err
		}
	}
	if err := a.slurmClient.UpsertAssociation(assoc); err != nil {
		return err
	}
	return a.limits.SetAppliedAssociation(ctx, assoc.Cluster, assoc.Account, assoc.User, assocProps(assoc))
}

// adoptEndpoint copies SLURM's conflicting GrpTRES and QoS into the owner's limits and QoS grant, and into assoc. SU caps come from core, so a conflict on one stays paused until Custos wins.
func (a *AssociationSubscriber) adoptEndpoint(ctx context.Context, assoc, live client.Association, sc limits.Scope, ownerID string, diffs models.ConflictDiffs) (client.Association, error) {
	prefix := conflictPrefix(assoc)
	if slices.ContainsFunc(diffs, func(d models.ConflictDiff) bool { return strings.HasPrefix(d.Property, prefix+"GrpTRESMins ") }) {
		return assoc, fmt.Errorf("only Custos can win an SU cap: %w", &events.ConflictError{Diffs: diffs})
	}
	stored, err := a.limits.Limits(ctx, sc, ownerID)
	if err != nil {
		return assoc, fmt.Errorf("get limits: %w", err)
	}
	adoptsLimits := false
	for _, d := range diffs {
		switch limit, tres, _ := strings.Cut(strings.TrimPrefix(d.Property, prefix), " "); limit {
		case "QoS":
			assoc.QoS, assoc.DefaultQoS = live.QoS, ""
			// The grant's first QoS is the default.
			if j := slices.Index(assoc.QoS, live.DefaultQoS); j > 0 {
				assoc.QoS[0], assoc.QoS[j] = assoc.QoS[j], assoc.QoS[0]
			}
			if len(assoc.QoS) > 0 {
				assoc.DefaultQoS = assoc.QoS[0]
			}
			if err := a.limits.SetQoSGrant(ctx, ownerID, assoc.QoS); err != nil {
				return assoc, fmt.Errorf("adopt qos grant: %w", err)
			}
		default:
			adoptsLimits = true
			stored = slices.DeleteFunc(stored, func(l limits.ResourceLimit) bool { return l.TRES == tres })
			if d.Endpoint != "" {
				count, err := strconv.ParseInt(d.Endpoint, 10, 64)
				if err != nil {
					return assoc, fmt.Errorf("adopt %s: %w", d.Property, err)
				}
				stored = append(stored, limits.ResourceLimit{TRES: tres, GrpTRES: &count})
			}
		}
	}
	if !adoptsLimits {
		return assoc, nil
	}
	if err := a.limits.SetLimits(ctx, sc, ownerID, stored); err != nil {
		return assoc, fmt.Errorf("adopt limits: %w", err)
	}
	assoc.Limits.GrpTRES = assocLimits(stored, nil).GrpTRES
	return assoc, nil
}
