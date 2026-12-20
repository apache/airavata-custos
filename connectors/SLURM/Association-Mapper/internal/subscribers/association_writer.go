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
	"math"
	"slices"
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// suCap caps the billing TRES at the SUs, as GrpTRESMins at one SU per billing-hour, on top of the minutes the account
// used before. Nil SUs is no cap; 0 blocks.
func suCap(sus *int64, usedBefore int64) []client.TRES {
	if sus == nil {
		return nil
	}
	return []client.TRES{{Type: "billing", Count: float64(*sus*60 + usedBefore)}}
}

// usedBefore returns the billing-minutes used on the allocation's account under the project's other allocations, on one
// resource and by one user; an empty ID covers all. Slurm never forgets them, so they would count against this
// allocation's caps.
func (a *AssociationSubscriber) usedBefore(ctx context.Context, allocationID, resourceID, userID string) (int64, error) {
	billingHours, err := a.coreService.GetRawUsageOfSiblingAllocations(ctx, allocationID, resourceID, userID)
	if err != nil {
		return 0, fmt.Errorf("get usage of sibling allocations: %w", err)
	}
	return int64(math.Ceil(billingHours * 60)), nil
}

// errNotProvisioned means the account does not exist on the cluster yet, so
// writing the association now would make slurmctld cache a failed uid lookup
// and reject the user's jobs. The account's provision event writes these.
var errNotProvisioned = errors.New("cluster account not provisioned yet")

// errConflict means the cluster holds member associations set outside Custos.
// The conflicting write waits until an admin resolves them on the cluster and retries it.
var errConflict = fmt.Errorf("%w: conflict with what was set outside Custos", events.ErrPermanent)

// checkConflict fails with errConflict, naming them, when any of the filter's member associations has another partition
// than the one Custos writes there: none on the allocation's account, the resource's on a child account.
func (a *AssociationSubscriber) checkConflict(filter client.AssocFilter, partition string) error {
	assocs, err := a.slurmClient.ListAssociations(filter)
	if err != nil {
		return fmt.Errorf("list associations: %w", err)
	}
	var found []string
	for _, x := range assocs {
		if x.User != "" && x.Partition != partition {
			found = append(found, fmt.Sprintf("%s/%s/%s/%s", x.Cluster, x.Account, x.User, x.Partition))
		}
	}
	if len(found) > 0 {
		return fmt.Errorf("%w: %s", errConflict, strings.Join(found, ", "))
	}
	return nil
}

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
		sameTRES(want.Limits.GrpTRESMins, got.Limits.GrpTRESMins)
}

func sameTRES(want, got []client.TRES) bool {
	if len(want) != len(got) {
		return false
	}
	counts := make(map[string]float64, len(want))
	for _, t := range want {
		counts[t.Type] = t.Count
	}
	for _, t := range got {
		if c, ok := counts[t.Type]; !ok || c != t.Count {
			return false
		}
	}
	return true
}

// noAllocation is every user's default account. It runs no jobs, so a job names the allocation it charges,
// and no allocation is anyone's default, which SLURM would refuse to remove.
const noAllocation = "none"

// writeAssociation upserts a user's association after making noAllocation their default; it starts no SLURM call once ctx ends.
func (a *AssociationSubscriber) writeAssociation(ctx context.Context, assoc client.Association, membershipID string) error {
	noJobs := int64(0)
	account := client.Account{Name: noAllocation, Description: "Default account; runs no jobs", GrpJobs: &noJobs}
	if err := a.checkDrift(ctx, assoc, membershipID); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if parent, _, nested := strings.Cut(assoc.Account, "+"); nested {
		if err := a.createChildAccount(assoc.Cluster, assoc.Account, parent); err != nil {
			return fmt.Errorf("create %s account: %w", assoc.Account, err)
		}
	}
	if err := a.slurmClient.CreateAccount(account, assoc.Cluster); err != nil {
		return fmt.Errorf("create %s account: %w", noAllocation, err)
	}
	if err := a.slurmClient.SetDefaultAccount(ctx, assoc.Cluster, assoc.User, noAllocation); err != nil {
		return fmt.Errorf("set default account: %w", err)
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := a.slurmClient.UpsertAssociation(assoc); err != nil {
		return err
	}
	return a.recordApplied(ctx, assoc, false)
}

// The event handlers use this. An event means something changed, so the records are written unless the
// member's associations in their accounts conflict, and the allocation's other accounts lose the member.
func (a *AssociationSubscriber) upsertAssociationsForMembership(ctx context.Context, membership models.ComputeAllocationMembership) error {
	associations, members, err := a.desiredAssociationsForMembership(ctx, membership)
	if err != nil || members == nil {
		return err
	}
	for _, x := range associations {
		if err := a.checkConflict(client.AssocFilter{Cluster: x.Cluster, Account: x.Account, User: x.User}, x.Partition); err != nil {
			return err
		}
	}
	// Only the reconcile pass bounds SLURM writes; a handler's ctx bounds its core lookups.
	var paused pausedConflicts
	for _, x := range associations {
		if err := a.writeAssociation(context.WithoutCancel(ctx), x, membership.ID); paused.add(err) {
			continue
		} else if err != nil {
			return fmt.Errorf("upsert association: %w", err)
		}
		slog.InfoContext(ctx, "Upserted association", "association", x)
	}
	for _, member := range members {
		if slices.ContainsFunc(associations, func(x client.Association) bool { return x.Account == member.Account }) {
			continue
		}
		if err := a.slurmClient.DeleteAssociation(member); err != nil {
			return fmt.Errorf("delete association: %w", err)
		}
	}
	return paused.err()
}

// Builds the member's associations: one per quota on its resource's child account, or one on the pool without quotas.
// Also returns the member on every account of the allocation, its own first; nil when the membership or allocation is not active.
func (a *AssociationSubscriber) desiredAssociationsForMembership(ctx context.Context, membership models.ComputeAllocationMembership) ([]client.Association, []client.AssocFilter, error) {
	allocation, err := a.coreService.GetComputeAllocation(ctx, membership.ComputeAllocationID)
	if err != nil {
		return nil, nil, fmt.Errorf("get compute allocation: %w", err)
	}
	if membership.MembershipStatus != models.ComputeAllocationMembershipActive || !activeAllocation(*allocation) {
		return nil, nil, nil
	}
	cluster, err := a.coreService.GetComputeCluster(ctx, allocation.ComputeClusterID)
	if err != nil {
		return nil, nil, fmt.Errorf("get compute cluster: %w", err)
	}
	csu, err := a.coreService.GetComputeClusterUserByPair(ctx, cluster.ID, membership.UserID)
	if errors.Is(err, service.ErrNotFound) {
		return nil, nil, errNotProvisioned
	}
	if err != nil {
		return nil, nil, fmt.Errorf("get compute cluster user: %w", err)
	}
	if csu.ProvisionedAt == nil {
		return nil, nil, errNotProvisioned
	}

	quotas, err := a.coreService.ListQuotasForComputeAllocationMembership(ctx, membership.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("list quotas for membership: %w", err)
	}
	resources, err := a.coreService.ListResourcesForAllocation(ctx, allocation.ID)
	if err != nil {
		return nil, nil, fmt.Errorf("list resources for allocation: %w", err)
	}
	members := []client.AssocFilter{{Cluster: cluster.Name, Account: slurmAccount(allocation.Name), User: csu.LocalUsername}}
	var associations []client.Association
	for _, r := range resources {
		account := client.ChildAccount(allocation.Name, r.Name)
		members = append(members, client.AssocFilter{Cluster: cluster.Name, Account: account, User: csu.LocalUsername})
		for _, q := range quotas {
			if q.ComputeClusterResourceID == r.ID {
				used, err := a.usedBefore(ctx, allocation.ID, r.ID, membership.UserID)
				if err != nil {
					return nil, nil, err
				}
				associations = append(associations, client.Association{
					Account:   account,
					Cluster:   cluster.Name,
					User:      csu.LocalUsername,
					Partition: r.Name,
					Limits:    client.AssocLimits{GrpTRESMins: suCap(q.SUAmount, used)},
				})
			}
		}
	}
	if len(associations) == 0 {
		associations = []client.Association{{Account: members[0].Account, Cluster: cluster.Name, User: csu.LocalUsername}}
	}
	return associations, members, nil
}
