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
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/limits"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/connectors/health"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/models"
)

// DefaultReconcileInterval is how often the sweep runs when the connector
// config does not set association_reconcile_interval.
const DefaultReconcileInterval = 5 * time.Minute

// DefaultProvisionGrace holds a just-provisioned account back for one sweep.
// The stamp means the registry write finished, but the account still has to
// reach the directory and the cluster's name cache, which Custos cannot
// observe. How long that takes is site-specific, hence configurable.
const DefaultProvisionGrace = 30 * time.Second

// StartReconciler runs the sweep until ctx is cancelled, beginning with an
// immediate pass so a restart backfills what it missed.
//
// The sweep, not the membership event, is what guarantees associations exist.
// The bus is in-process with no persistence or replay, so a restart or a
// failed handler loses an event for good and the member cannot submit jobs,
// silently. Re-declaring every pass makes a lost event cost latency instead.
func (a *AssociationSubscriber) StartReconciler(ctx context.Context) {
	interval := a.reconcileInterval
	if interval <= 0 {
		interval = DefaultReconcileInterval
	}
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
	sweepCtx, cancel := context.WithTimeout(ctx, reconcileSweepTimeout)
	defer cancel()

	clusters, err := a.coreService.ListComputeClusters(sweepCtx)
	if err != nil {
		slog.ErrorContext(ctx, "Association reconciler: failed to list compute clusters", "error", err)
		return
	}

	a.refreshCatalog(sweepCtx, clusters)
	for _, cluster := range clusters {
		a.reconcileCluster(sweepCtx, cluster)
	}
}

// refreshCatalog replaces the stored QoS and partitions of the cluster slurmrestd serves, the one whose name it reports,
// with those it lists. Each keeps its last rows if slurmrestd cannot list it.
func (a *AssociationSubscriber) refreshCatalog(ctx context.Context, clusters []models.ComputeCluster) {
	clusterIDs := make(map[string]string, len(clusters))
	for _, cluster := range clusters {
		clusterIDs[cluster.Name] = cluster.ID
	}
	if name, slurmQoS, err := a.slurmClient.ListQoS(); err != nil {
		slog.WarnContext(ctx, "Association reconciler: could not list QoS, keeping the last ones", "error", err)
	} else if clusterID, ok := clusterIDs[name]; ok {
		qos := make([]limits.QoS, 0, len(slurmQoS))
		for _, q := range slurmQoS {
			qos = append(qos, limits.QoS{Name: q.Name, Description: q.Description, Flags: q.Flags, MaxWallPerJob: q.MaxWallPerJob})
		}
		if err := a.limits.ReplaceClusterQoS(ctx, clusterID, qos); err != nil {
			slog.ErrorContext(ctx, "Association reconciler: could not store QoS", "cluster", name, "error", err)
		}
	} else {
		slog.WarnContext(ctx, "Association reconciler: slurmrestd serves no Custos cluster, not storing QoS", "cluster", name)
	}
	if name, slurmPartitions, err := a.slurmClient.ListPartitions(); err != nil {
		slog.WarnContext(ctx, "Association reconciler: could not list partitions, keeping the last ones", "error", err)
	} else if clusterID, ok := clusterIDs[name]; ok {
		partitions := make([]limits.Partition, 0, len(slurmPartitions))
		for _, p := range slurmPartitions {
			partitions = append(partitions, limits.Partition{Name: p.Name, QoS: p.QoS, State: p.State, TotalNodes: p.TotalNodes, TotalCPUs: p.TotalCPUs})
		}
		if err := a.limits.ReplaceClusterPartitions(ctx, clusterID, partitions); err != nil {
			slog.ErrorContext(ctx, "Association reconciler: could not store partitions", "cluster", name, "error", err)
		}
	} else {
		slog.WarnContext(ctx, "Association reconciler: slurmrestd serves no Custos cluster, not storing partitions", "cluster", name)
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

	// The account and user pairs holding a partition association, which Custos does not write.
	conflicts := make(map[assocKey]struct{})
	for _, assoc := range existing {
		if assoc.Partition != "" {
			conflicts[assocKey{account: assoc.Account, user: assoc.User}] = struct{}{}
		}
	}
	desired := make(map[assocKey]struct{})
	written := 0
	for _, csu := range clusterUsers {
		if csu.ProvisionedAt == nil {
			continue
		}
		memberships, err := a.coreService.ListAllocationsForUser(ctx, csu.UserID)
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
			record, err := a.desiredAssociationForMembership(ctx, membership)
			if errors.Is(err, errNotProvisioned) {
				continue
			}
			if err != nil {
				slog.ErrorContext(ctx, "Association reconciler: failed to resolve desired association",
					"membership_id", membership.ID, "error", err)
				return
			}
			// Memberships span clusters; each cluster's pass writes and prunes its own.
			if record == nil || record.Cluster != cluster.Name {
				continue
			}
			desired[keyOf(*record)] = struct{}{}
			// The grace only holds back the write. The association is still
			// desired, so a member provisioned moments ago is never pruned.
			if !a.readyForAssociation(csu) {
				continue
			}
			if _, ok := conflicts[keyOf(*record)]; ok {
				slog.WarnContext(ctx, "Association reconciler: conflict, left the member for an admin",
					"account", record.Account, "user", record.User)
				continue
			}
			// A user without the no-allocation association predates it, so the write also moves their default.
			_, hasDefault := existing[assocKey{account: noAllocation, user: record.User}]
			if got, ok := existing[keyOf(*record)]; ok && sameLimits(*record, got) && hasDefault {
				continue
			}
			if err := a.writeAssociation(ctx, *record, membership.ID); err != nil {
				slog.ErrorContext(ctx, "Association reconciler: failed to upsert association",
					"membership_id", membership.ID, "error", err)
				continue
			}
			written++
		}
	}

	managed, err := a.managedAccounts(ctx, cluster.ID)
	if err != nil {
		slog.ErrorContext(ctx, "Association reconciler: could not list allocations, skipping SU caps and removal",
			"cluster", cluster.Name, "error", err)
		return
	}
	a.syncAccountSUCaps(ctx, cluster, existing, managed)
	removed := a.pruneStaleAssociations(ctx, cluster, existing, desired, managed)
	slog.DebugContext(ctx, "Association reconciler pass complete",
		"cluster", cluster.Name, "written", written, "removed", removed)
}

// pruneStaleAssociations removes member associations the allocations no longer
// call for. Two things are never touched: associations on accounts Custos does
// not manage, and the account-level records that carry an allocation's own
// limits rather than a member's access. An active member's partition
// association is a conflict, left for an admin.
func (a *AssociationSubscriber) pruneStaleAssociations(ctx context.Context, cluster models.ComputeCluster, existing map[assocKey]client.Association, desired map[assocKey]struct{}, managed map[string]models.ComputeAllocation) int {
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

	removed := 0
	for key, assoc := range existing {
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

// syncAccountSUCaps sets each existing account's SU cap to its allocation's active mappings' SUs, writing only on a
// change, so the cap switches to a renewal's SUs once it starts and to 0 during a gap.
func (a *AssociationSubscriber) syncAccountSUCaps(ctx context.Context, cluster models.ComputeCluster, existing map[assocKey]client.Association, managed map[string]models.ComputeAllocation) {
	for account, allocation := range managed {
		got, ok := existing[assocKey{account: account}]
		if !ok {
			continue
		}
		want := accountWithSUCap(cluster.Name, got.Account, []client.Association{got}, allocation.SUAmount)
		if sameLimits(want, got) {
			continue
		}
		if err := a.writeAccount(ctx, allocation); err != nil { // A conflict leaves the account alone.
			slog.ErrorContext(ctx, "Association reconciler: failed to set the account SU cap", "account", got.Account, "error", err)
			continue
		}
		slog.InfoContext(ctx, "Set the account SU cap", "account", got.Account, "su_amount", allocation.SUAmount)
	}
}

// managedAccounts maps the Slurm account names Custos owns on a cluster to their allocations.
func (a *AssociationSubscriber) managedAccounts(ctx context.Context, clusterID string) (map[string]models.ComputeAllocation, error) {
	allocations, err := a.coreService.ListComputeAllocationsByCluster(ctx, clusterID)
	if err != nil {
		return nil, err
	}
	names := make(map[string]models.ComputeAllocation, len(allocations))
	for _, allocation := range allocations {
		names[slurmAccount(allocation.Name)] = allocation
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
	grace := a.provisionGrace
	if grace <= 0 {
		grace = DefaultProvisionGrace
	}
	return time.Since(*csu.ProvisionedAt) >= grace
}
