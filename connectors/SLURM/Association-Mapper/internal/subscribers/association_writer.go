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
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// suCap caps the billing TRES at the SUs, as GrpTRESMins at one SU per billing-hour, on top of the minutes the account
// used before. No SUs is no cap.
func suCap(sus, usedBefore int64) []client.TRES {
	if sus <= 0 {
		return nil
	}
	return []client.TRES{{Type: "billing", Count: float64(sus*60 + usedBefore)}}
}

// usedBefore returns the billing-minutes used on the allocation's account under the project's other allocations, by one
// user or, with an empty userID, by all. Slurm never forgets them, so they would count against this allocation's cap.
func (a *AssociationSubscriber) usedBefore(ctx context.Context, allocationID, userID string) (int64, error) {
	billingHours, err := a.coreService.GetRawUsageOfSiblingAllocations(ctx, allocationID, userID)
	if err != nil {
		return 0, fmt.Errorf("get usage of sibling allocations: %w", err)
	}
	return int64(math.Ceil(billingHours * 60)), nil
}

// errNotProvisioned means the account does not exist on the cluster yet, so
// writing the association now would make slurmctld cache a failed uid lookup
// and reject the user's jobs. The account's provision event writes these.
var errNotProvisioned = errors.New("cluster account not provisioned yet")

// errConflict means the cluster holds associations or limits set outside Custos.
// The conflicting write waits until an admin resolves them on the cluster and retries it.
var errConflict = fmt.Errorf("%w: conflict with what was set outside Custos", events.ErrPermanent)

// checkConflict fails with errConflict, naming them, when any of the filter's associations has a partition. Custos writes none.
func (a *AssociationSubscriber) checkConflict(filter client.AssocFilter) error {
	assocs, err := a.slurmClient.ListAssociations(filter)
	if err != nil {
		return fmt.Errorf("list associations: %w", err)
	}
	var found []string
	for _, x := range assocs {
		if x.Partition != "" {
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
func (a *AssociationSubscriber) writeAssociation(ctx context.Context, assoc client.Association) error {
	noJobs := int64(0)
	account := client.Account{Name: noAllocation, Description: "Default account; runs no jobs", GrpJobs: &noJobs}
	if err := ctx.Err(); err != nil {
		return err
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
	return a.slurmClient.UpsertAssociation(assoc)
}

// The event handlers use this. An event means something changed, so the
// record is written unless the member's associations in the account conflict.
func (a *AssociationSubscriber) upsertAssociationsForMembership(ctx context.Context, membership models.ComputeAllocationMembership) error {
	association, err := a.desiredAssociationForMembership(ctx, membership)
	if err != nil || association == nil {
		return err
	}
	member := client.AssocFilter{Cluster: association.Cluster, Account: association.Account, User: association.User}
	if err := a.checkConflict(member); err != nil {
		return err
	}
	// Only the reconcile pass bounds SLURM writes; a handler's ctx bounds its core lookups.
	if err := a.writeAssociation(context.WithoutCancel(ctx), *association); err != nil {
		return fmt.Errorf("upsert association: %w", err)
	}
	slog.InfoContext(ctx, "Upserted association", "association", *association)
	return nil
}

// Builds the member's association without writing it. It has no partition,
// so the cluster's own partition settings decide where the member can run.
// Returns nil when the membership or allocation is not active.
func (a *AssociationSubscriber) desiredAssociationForMembership(ctx context.Context, membership models.ComputeAllocationMembership) (*client.Association, error) {
	allocation, err := a.coreService.GetComputeAllocation(ctx, membership.ComputeAllocationID)
	if err != nil {
		return nil, fmt.Errorf("get compute allocation: %w", err)
	}
	if membership.MembershipStatus != models.ComputeAllocationMembershipActive || !activeAllocation(*allocation) {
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

	quotas, err := a.coreService.ListQuotasForComputeAllocationMembership(ctx, membership.ID)
	if err != nil {
		return nil, fmt.Errorf("list quotas for membership: %w", err)
	}
	var sus int64
	for _, o := range quotas {
		sus += o.SUAmount
	}
	var used int64
	if sus > 0 {
		if used, err = a.usedBefore(ctx, allocation.ID, membership.UserID); err != nil {
			return nil, err
		}
	}
	return &client.Association{
		Account: slurmAccount(allocation.Name),
		Cluster: cluster.Name,
		User:    csu.LocalUsername,
		Limits:  client.AssocLimits{GrpTRESMins: suCap(sus, used)}, // The association covers every partition, so the quotas add up to one SU cap.
	}, nil
}
