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
	"log/slog"
	"slices"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/connectors/health"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// StartReconciler runs the sweep until ctx is cancelled, beginning with an
// immediate pass so a restart backfills what it missed.
//
// The sweep, not the membership event, is what guarantees associations exist.
// The bus is in-process with no persistence or replay, so a restart or a
// failed handler loses an event for good and the member cannot submit jobs,
// silently. Re-declaring every pass makes a lost event cost latency instead.
func (a *AssociationSubscriber) StartReconciler(ctx context.Context) {
	interval := a.reconcileInterval
	slog.Info("Starting SLURM association reconciler", "interval", interval)

	a.reconcile(ctx)
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			slog.Info("Stopping SLURM association reconciler", "reason", ctx.Err())
			return
		case <-ticker.C:
			a.reconcile(ctx)
		}
	}
}

// reconcile compares what the cluster has against what the allocations say it
// should have, and applies the difference in both directions: it writes what
// is missing or drifted, and removes access that should no longer exist.
//
// Removal matters more than creation here. A lost creation event only delays
// access, but a lost deactivation leaves a member able to submit indefinitely
// with nothing reporting it.
func (a *AssociationSubscriber) reconcile(ctx context.Context) {
	ctx, span := tracing.Start(ctx, "slurm.reconcile")
	defer span.End()
	sweepCtx, cancel := context.WithTimeout(ctx, service.ReconcileTimeout)
	defer cancel()

	clusters, err := a.coreService.ListComputeClusters(sweepCtx)
	if err != nil {
		slog.ErrorContext(ctx, "Association reconciler: failed to list compute clusters", "error", err)
		return
	}

	for _, cluster := range clusters {
		a.reconcileCluster(sweepCtx, cluster)
	}
}

func (a *AssociationSubscriber) reconcileCluster(ctx context.Context, cluster models.ComputeCluster) {
	clusterUsers, err := a.coreService.ListComputeClusterUsersByCluster(ctx, cluster.ID)
	if err != nil {
		slog.ErrorContext(ctx, "Association reconciler: failed to list cluster users", "cluster_id", cluster.ID, "error", err)
		return
	}

	existing, err := a.existingAssociations(ctx, cluster.Name)
	health.Record(a.name, cluster.ID, err)
	if err != nil {
		slog.WarnContext(ctx, "Association reconciler: could not read current associations, skipping cluster",
			"cluster", cluster.Name, "error", err)
		return
	}

	// The partitions each member holds in an account; any but the one Custos writes there is a conflict.
	partitions := make(map[assocKey][]string)
	for _, assoc := range existing {
		if assoc.User != "" {
			member := assocKey{account: assoc.Account, user: assoc.User}
			partitions[member] = append(partitions[member], assoc.Partition)
		}
	}
	desired := make(map[assocKey]struct{})
	written := 0
	for _, csu := range clusterUsers {
		if csu.ProvisionedAt == nil {
			continue
		}
		memberships, err := a.coreService.ListComputeAllocationMembershipsForUser(ctx, csu.UserID)
		if err != nil {
			slog.ErrorContext(ctx, "Association reconciler: failed to list memberships", "user_id", csu.UserID, "error", err)
			// Without this user's memberships the desired set is incomplete,
			// so pruning could revoke access that is actually valid.
			return
		}
		for _, membership := range memberships {
			if membership.MembershipStatus != models.ComputeAllocationMembershipActive {
				continue
			}
			records, _, err := a.desiredAssociationsForMembership(ctx, membership)
			if errors.Is(err, errNotProvisioned) {
				continue
			}
			if err != nil {
				slog.ErrorContext(ctx, "Association reconciler: failed to resolve desired association",
					"membership_id", membership.ID, "error", err)
				return
			}
			for _, record := range records {
				// Memberships span clusters; each cluster's pass writes and prunes its own.
				if record.Cluster != cluster.Name {
					continue
				}
				member := assocKey{account: record.Account, user: record.User}
				desired[member], desired[keyOf(record)] = struct{}{}, struct{}{}
				// The grace only holds back the write. The association is still
				// desired, so a member provisioned moments ago is never pruned.
				if !a.readyForAssociation(csu) {
					continue
				}
				if slices.ContainsFunc(partitions[member], func(p string) bool { return p != record.Partition }) {
					slog.WarnContext(ctx, "Association reconciler: conflict, left the member for an admin",
						"account", record.Account, "user", record.User)
					continue
				}
				// A user without the no-allocation association predates it, so the write also moves their default.
				_, hasDefault := existing[assocKey{account: noAllocation, user: record.User}]
				if got, ok := existing[keyOf(record)]; ok && sameLimits(record, got) && hasDefault {
					if err := a.recordApplied(ctx, record, true); err != nil {
						slog.ErrorContext(ctx, "Association reconciler: failed to record association",
							"membership_id", membership.ID, "error", err)
					}
					continue
				}
				if err := a.writeAssociation(ctx, record, membership.ID); errors.Is(err, errConflictHeld) {
					continue
				} else if err != nil {
					slog.ErrorContext(ctx, "Association reconciler: failed to upsert association",
						"membership_id", membership.ID, "error", err)
					continue
				}
				written++
			}
		}
	}

	removed := a.pruneStaleAssociations(ctx, cluster, existing, desired)
	slog.DebugContext(ctx, "Association reconciler pass complete",
		"cluster", cluster.Name, "written", written, "removed", removed)
}

// pruneStaleAssociations removes member associations the allocations no longer
// call for. Two things are never touched: associations on accounts Custos does
// not manage, and the account-level records that carry an allocation's own
// limits rather than a member's access. An active member's association with
// another partition is a conflict, left for an admin.
func (a *AssociationSubscriber) pruneStaleAssociations(ctx context.Context, cluster models.ComputeCluster, existing map[assocKey]client.Association, desired map[assocKey]struct{}) int {
	if len(existing) == 0 {
		return 0
	}
	// An empty desired set almost always means a failed lookup rather than
	// nobody being entitled to anything, and acting on it would revoke the
	// whole cluster. Refuse.
	if len(desired) == 0 {
		slog.WarnContext(ctx, "Association reconciler: nothing is desired on this cluster, skipping removal",
			"cluster", cluster.Name, "existing", len(existing))
		return 0
	}

	managed, err := a.managedAccounts(ctx, cluster.ID, existing)
	if err != nil {
		slog.ErrorContext(ctx, "Association reconciler: could not list allocations, skipping removal",
			"cluster", cluster.Name, "error", err)
		return 0
	}

	removed := 0
	for key, assoc := range existing {
		if ctx.Err() != nil {
			break
		}
		if assoc.User == "" {
			continue
		}
		if _, ok := managed[assoc.Account]; !ok {
			continue
		}
		if _, ok := desired[key]; ok {
			continue
		}
		if _, ok := desired[assocKey{account: assoc.Account, user: assoc.User}]; ok {
			slog.WarnContext(ctx, "Association reconciler: conflict, left the association for an admin",
				"account", assoc.Account, "user", assoc.User, "partition", assoc.Partition)
			continue
		}
		filter := client.AssocFilter{
			Cluster:   cluster.Name,
			Account:   assoc.Account,
			User:      assoc.User,
			Partition: assoc.Partition,
		}
		if err := a.slurmClient.DeleteAssociation(filter); err != nil {
			slog.ErrorContext(ctx, "Association reconciler: failed to remove stale association",
				"account", assoc.Account, "user", assoc.User, "partition", assoc.Partition, "error", err)
			continue
		}
		slog.InfoContext(ctx, "Removed stale association",
			"account", assoc.Account, "user", assoc.User, "partition", assoc.Partition)
		removed++
	}
	return removed
}

// managedAccounts is the set of Slurm account names Custos owns on a cluster, with the child accounts nested under them.
func (a *AssociationSubscriber) managedAccounts(ctx context.Context, clusterID string, existing map[assocKey]client.Association) (map[string]struct{}, error) {
	allocations, err := a.coreService.ListComputeAllocationsByCluster(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	names := make(map[string]struct{}, len(allocations))
	for _, allocation := range allocations {
		names[slurmAccount(allocation.Name)] = struct{}{}
	}
	for _, x := range existing {
		if _, ok := names[x.ParentAccount]; ok && x.User == "" {
			names[x.Account] = struct{}{}
		}
	}
	return names, nil
}

// existingAssociations indexes the cluster's current associations by key.
func (a *AssociationSubscriber) existingAssociations(ctx context.Context, clusterName string) (map[assocKey]client.Association, error) {
	assocs, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: clusterName})
	if err != nil {
		return nil, err
	}
	byKey := make(map[assocKey]client.Association, len(assocs))
	for _, assoc := range assocs {
		byKey[keyOf(assoc)] = assoc
	}
	return byKey, nil
}

// readyForAssociation reports whether the account has been provisioned long
// enough for the cluster to resolve it.
func (a *AssociationSubscriber) readyForAssociation(csu models.ComputeClusterUser) bool {
	if csu.ProvisionedAt == nil {
		return false
	}
	return time.Since(*csu.ProvisionedAt) >= a.provisionGrace
}
