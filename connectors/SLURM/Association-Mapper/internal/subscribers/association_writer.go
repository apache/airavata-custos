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
	"maps"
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

// Reports if the current SLURM association state needs an update to reach the desired state.
// Limits set outside Custos are left as-is.
func needsLimitUpdate(current, desired client.Association) bool {
	return client.NeedsTRESUpdate(current.Limits.GrpTRES, desired.Limits.GrpTRES) ||
		client.NeedsTRESUpdate(current.Limits.GrpTRESMins, desired.Limits.GrpTRESMins) ||
		!client.HasTRES(current.Limits.MaxTRESPerJob, desired.Limits.MaxTRESPerJob)
}

// noAllocation is every user's default account. It runs no jobs, so a job names the allocation it charges,
// and no allocation is anyone's default, which SLURM would refuse to remove.
const noAllocation = "none"

// writeAssociation upserts a user's association after making noAllocation their default.
func (a *AssociationSubscriber) writeAssociation(ctx context.Context, assoc client.Association) error {
	return a.upsertAssociation(ctx, assoc, func() error {
		noJobs := int64(0)
		account := client.Account{Name: noAllocation, Description: "Default account; runs no jobs", GrpJobs: &noJobs}
		if err := a.slurmClient.CreateAccount(account, assoc.Cluster); err != nil {
			return fmt.Errorf("create %s account: %w", noAllocation, err)
		}
		if err := a.slurmClient.SetDefaultAccount(assoc.Cluster, assoc.User, noAllocation); err != nil {
			return fmt.Errorf("set default account: %w", err)
		}
		return nil
	})
}

// upsertAssociation runs prepare, if any, then writes assoc, unless SLURM changed it since Custos last applied it.
func (a *AssociationSubscriber) upsertAssociation(ctx context.Context, assoc client.Association, prepare func() error) error {
	live, err := a.liveAssociation(assoc)
	if err != nil {
		return err
	}
	return a.applyAssociation(ctx, assoc, live, func(write client.Association) error {
		if prepare != nil {
			if err := prepare(); err != nil {
				return err
			}
		}
		return a.slurmClient.UpsertAssociation(write)
	})
}

// The event handlers use this. An event means something changed, so the
// record is written without checking the cluster first.
func (a *AssociationSubscriber) upsertAssociationsForMembership(ctx context.Context, membership models.ComputeAllocationMembership) error {
	association, err := a.desiredAssociationForMembership(ctx, membership)
	if err != nil || association == nil {
		return err
	}
	if err := a.clearDroppedLimits(ctx, association); err != nil {
		return err
	}
	if err := a.writeAssociation(ctx, *association); err != nil {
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

// clearDroppedLimits adds a NoLimit to assoc for each limit Custos applied to it before and no longer sets.
func (a *AssociationSubscriber) clearDroppedLimits(ctx context.Context, assoc *client.Association) error {
	applied, err := a.coreService.GetConnectorAppliedState(ctx, a.name, assocTarget(*assoc))
	if err != nil {
		return fmt.Errorf("get applied state: %w", err)
	}
	assoc.Limits.GrpTRES = clearDropped(assoc.Limits.GrpTRES, applied, "GrpTRES")
	assoc.Limits.GrpTRESMins = clearDropped(assoc.Limits.GrpTRESMins, applied, "GrpTRESMins")
	assoc.Limits.MaxTRESPerJob = clearDropped(assoc.Limits.MaxTRESPerJob, applied, "MaxTRESPerJob")
	return nil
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

// clearDropped adds a NoLimit for each limit Custos applied under limit that list no longer sets.
func clearDropped(list []client.TRES, applied props, limit string) []client.TRES {
	for _, property := range slices.Sorted(maps.Keys(applied)) {
		value := applied[property]
		key, ok := strings.CutPrefix(property, limit+" ")
		if !ok || value == "" || slices.ContainsFunc(list, func(t client.TRES) bool { return tresKey(t) == key }) {
			continue
		}
		list = append(list, tresFor(key, client.NoLimit))
	}
	return list
}
