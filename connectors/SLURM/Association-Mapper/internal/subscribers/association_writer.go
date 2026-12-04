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

package subscribers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// tresFor builds a SLURM TRES from a stored resource type and count. A GRES
// resource is stored joined as "gres/gpu" but SLURM wants it split into type
// and name; a plain resource like "cpu" has no name.
func tresFor(resourceType string, count int64) client.TRES {
	if typ, name, ok := strings.Cut(resourceType, "/"); ok {
		return client.TRES{Type: typ, Name: name, Count: float64(count)}
	}
	return client.TRES{Type: resourceType, Count: float64(count)}
}

// errNotProvisioned means the account does not exist on the cluster yet, so
// writing the association now would make slurmctld cache a failed uid lookup
// and reject the user's jobs. The reconciler retries these.
var errNotProvisioned = errors.New("cluster account not provisioned yet")

// assocKey identifies an association the way Slurm does. Cluster is not part
// of it because callers scope their lookups to one cluster already.
type assocKey struct {
	account   string
	user      string
	partition string
}

func keyOf(a client.Association) assocKey {
	return assocKey{account: a.Account, user: a.User, partition: a.Partition}
}

// sameLimits reports whether two associations already carry the same limits.
// Only the limits are compared: the key fields match by construction.
func sameLimits(want, got client.Association) bool {
	return sameTRES(want.Limits.GrpTRES, got.Limits.GrpTRES) &&
		sameTRES(want.Limits.GrpTRESMins, got.Limits.GrpTRESMins) &&
		client.HasTRES(got.Limits.MaxTRESPerJob, want.Limits.MaxTRESPerJob)
}

func sameTRES(want, got []client.TRES) bool {
	return len(want) == len(got) && client.HasTRES(got, want)
}

// noAllocation is every user's default account. It runs no jobs, so a job names the allocation it charges,
// and no allocation is anyone's default, which SLURM would refuse to remove.
const noAllocation = "none"

// writeAssociation upserts a user's association after making noAllocation their default.
func (a *AssociationSubscriber) writeAssociation(assoc client.Association) error {
	noJobs := int64(0)
	account := client.Account{Name: noAllocation, Description: "Default account; runs no jobs", GrpJobs: &noJobs}
	if err := a.slurmClient.CreateAccount(account, assoc.Cluster); err != nil {
		return fmt.Errorf("create %s account: %w", noAllocation, err)
	}
	if err := a.slurmClient.SetDefaultAccount(assoc.Cluster, assoc.User, noAllocation); err != nil {
		return fmt.Errorf("set default account: %w", err)
	}
	return a.upsertAssociation(assoc)
}

// upsertAssociation writes assoc, clearing the limits its live association holds and assoc leaves out.
func (a *AssociationSubscriber) upsertAssociation(assoc client.Association) error {
	current, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: assoc.Cluster, Account: assoc.Account, User: assoc.User, Partition: assoc.Partition})
	if err != nil {
		return fmt.Errorf("list association: %w", err)
	}
	for _, c := range current {
		if keyOf(c) == keyOf(assoc) {
			assoc.Limits.GrpTRES = clearUnlisted(assoc.Limits.GrpTRES, c.Limits.GrpTRES)
			assoc.Limits.GrpTRESMins = clearUnlisted(assoc.Limits.GrpTRESMins, c.Limits.GrpTRESMins)
			assoc.Limits.MaxTRESPerJob = clearUnlisted(assoc.Limits.MaxTRESPerJob, c.Limits.MaxTRESPerJob)
		}
	}
	return a.slurmClient.UpsertAssociation(assoc)
}

// clearUnlisted returns want plus a -1 count, which clears a limit in SLURM, for each TRES current limits and want does not.
func clearUnlisted(want, current []client.TRES) []client.TRES {
	for _, c := range current {
		if !slices.ContainsFunc(want, func(t client.TRES) bool { return t.Type == c.Type && t.Name == c.Name }) {
			want = append(want, client.TRES{Type: c.Type, Name: c.Name, Count: -1})
		}
	}
	return want
}

// The event handlers use this. An event means something changed, so the
// record is written without checking the cluster first.
func (a *AssociationSubscriber) upsertAssociationsForMembership(ctx context.Context, membership models.ComputeAllocationMembership) error {
	association, err := a.desiredAssociationForMembership(ctx, membership)
	if err != nil || association == nil {
		return err
	}
	if err := a.writeAssociation(*association); err != nil {
		return fmt.Errorf("upsert association: %w", err)
	}
	slog.InfoContext(ctx, "Upserted association", "association", *association)
	return nil
}

// Builds the member's association without writing it. It has no partition,
// so the cluster's own partition settings decide where the member can run.
// Returns nil when the membership or allocation is not active.
func (a *AssociationSubscriber) desiredAssociationForMembership(ctx context.Context, membership models.ComputeAllocationMembership) (*client.Association, error) {
	if membership.MembershipStatus != models.ACTIVE {
		return nil, nil
	}
	allocation, err := a.coreService.GetComputeAllocation(ctx, membership.ComputeAllocationID)
	if err != nil {
		return nil, fmt.Errorf("get compute allocation: %w", err)
	}
	if !activeAllocation(*allocation) {
		return nil, nil
	}
	cluster, err := a.coreService.GetComputeCluster(ctx, allocation.ComputeClusterID)
	if err != nil {
		return nil, fmt.Errorf("get compute cluster: %w", err)
	}
	csu, err := a.coreService.GetComputeClusterUserByPair(ctx, cluster.ID, membership.UserID)
	if errors.Is(err, service.ErrNotFound) {
		return nil, errNotProvisioned
	}
	if err != nil {
		return nil, fmt.Errorf("get compute cluster user: %w", err)
	}
	if csu.ProvisionedAt == nil {
		return nil, errNotProvisioned
	}

	// SLURM keeps a user's QoS when the write leaves it out, so a member without its own gets the allocation's.
	qos, err := a.qosGrants.MembershipQoS(ctx, membership.ID)
	if err == nil && len(qos) == 0 {
		qos, err = a.qosGrants.AllocationQoS(ctx, allocation.ID)
	}
	if err != nil {
		return nil, fmt.Errorf("get qos: %w", err)
	}
	return &client.Association{
		Account: slurmAccount(allocation.Name),
		Cluster: cluster.Name,
		User:    csu.LocalUsername,
		QoS:     qos,
		Limits:  assocLimits(membership.ResourceLimits),
	}, nil
}

// sameQoS reports whether got already grants want's QoS, in any order. SLURM
// reads back inherited lists as its own, so an empty want always matches.
func sameQoS(want, got client.Association) bool {
	return len(want.QoS) == 0 || slices.Equal(slices.Sorted(slices.Values(want.QoS)), slices.Sorted(slices.Values(got.QoS)))
}

// assocLimits maps resource limits to SLURM association limits.
func assocLimits(resourceLimits []models.ResourceLimit) client.AssocLimits {
	var limits client.AssocLimits
	for _, l := range resourceLimits {
		limits.GrpTRES = appendLimit(limits.GrpTRES, l.ResourceType, l.Limit)
		limits.GrpTRESMins = appendLimit(limits.GrpTRESMins, l.ResourceType, l.MaxMinutes)
		limits.MaxTRESPerJob = appendLimit(limits.MaxTRESPerJob, l.ResourceType, l.MaxPerJob)
	}
	return limits
}
