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

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// removeAssociationsForMembership revokes one member's access to one
// allocation, for when their membership is deactivated or deleted. Their
// access to other allocations, and everyone else's access to this one, is
// untouched.
func (a *AssociationSubscriber) removeAssociationsForMembership(ctx context.Context, membership models.ComputeAllocationMembership) error {
	allocation, err := a.coreService.GetComputeAllocation(ctx, membership.ComputeAllocationID)
	if errors.Is(err, service.ErrNotFound) {
		return leftToCleanup(membership, "allocation")
	}
	if err != nil {
		return fmt.Errorf("get compute allocation: %w", err)
	}
	if active, err := a.activeSibling(ctx, *allocation); err != nil || active {
		return err
	}
	cluster, err := a.coreService.GetComputeCluster(ctx, allocation.ComputeClusterID)
	if err != nil {
		return fmt.Errorf("get compute cluster: %w", err)
	}
	csu, err := a.coreService.GetComputeClusterUserByPair(ctx, cluster.ID, membership.UserID)
	if errors.Is(err, service.ErrNotFound) {
		return leftToCleanup(membership, "cluster account")
	}
	if err != nil {
		return fmt.Errorf("get compute cluster user: %w", err)
	}

	resources, err := a.coreService.ListResourcesForAllocation(ctx, allocation.ID)
	if err != nil {
		return fmt.Errorf("list resources for allocation: %w", err)
	}
	accounts := []string{slurmAccount(allocation.Name)}
	for _, r := range resources {
		accounts = append(accounts, client.ChildAccount(allocation.Name, r.Name))
	}
	for _, account := range accounts {
		if err := a.slurmClient.DeleteAssociation(client.AssocFilter{Cluster: cluster.Name, Account: account, User: csu.LocalUsername}); err != nil {
			return fmt.Errorf("delete associations for %s on %s: %w", csu.LocalUsername, account, err)
		}
	}
	slog.InfoContext(ctx, "Removed associations for membership",
		"user", csu.LocalUsername, "account", allocation.Name, "cluster", cluster.Name)
	return nil
}

// leftToCleanup ends a membership revoke whose allocation or cluster account is
// already gone. Retrying cannot bring it back; the allocation delete or the
// reconciler removes whatever associations remain.
func leftToCleanup(membership models.ComputeAllocationMembership, missing string) error {
	slog.Info("Nothing to revoke for membership, its "+missing+" is gone",
		"membership_id", membership.ID, "user_id", membership.UserID)
	return nil
}

// removeAssociationsForAllocation drops every member's access to an allocation
// at once, for when the allocation itself stops being usable.
func (a *AssociationSubscriber) removeAssociationsForAllocation(ctx context.Context, allocation models.ComputeAllocation) error {
	cluster, err := a.coreService.GetComputeCluster(ctx, allocation.ComputeClusterID)
	if err != nil {
		return fmt.Errorf("get compute cluster: %w", err)
	}
	if active, err := a.activeSibling(ctx, allocation); err != nil || active {
		return err
	}
	// A deleted allocation's mappings are gone, so its child accounts come from SLURM.
	assocs, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: cluster.Name})
	if err != nil {
		return fmt.Errorf("list associations: %w", err)
	}
	accounts := []string{slurmAccount(allocation.Name)}
	for _, x := range assocs {
		if x.User == "" && x.ParentAccount == accounts[0] {
			accounts = append(accounts, x.Account)
		}
	}
	for _, account := range accounts {
		if err := a.slurmClient.DeleteAssociation(client.AssocFilter{Cluster: cluster.Name, Account: account}); err != nil {
			return fmt.Errorf("delete associations for allocation account %s: %w", account, err)
		}
	}
	slog.InfoContext(ctx, "Removed associations for allocation",
		"account", allocation.Name, "cluster", cluster.Name)
	return nil
}

// activeSibling reports whether another allocation of the project is active on the cluster, and so uses the same account.
// While there is one, the sweep removes who may not use the account.
func (a *AssociationSubscriber) activeSibling(ctx context.Context, allocation models.ComputeAllocation) (bool, error) {
	siblings, err := a.coreService.ListComputeAllocationsByProject(ctx, allocation.ProjectID)
	if err != nil {
		return false, fmt.Errorf("list project allocations: %w", err)
	}
	return slices.ContainsFunc(siblings, func(s models.ComputeAllocation) bool {
		return s.ID != allocation.ID && s.ComputeClusterID == allocation.ComputeClusterID && activeAllocation(s)
	}), nil
}

// takeOverSUCaps writes the caps of the allocation that holds the account and its child accounts, which may still carry
// those of the project's previous allocation.
func (a *AssociationSubscriber) takeOverSUCaps(ctx context.Context, clusterName string, allocation models.ComputeAllocation) error {
	var sus *int64 // An allocation with no SUs is uncapped.
	if rounded := int64(math.Round(allocation.SUAmount)); rounded > 0 {
		sus = &rounded
	}
	if err := a.setSUCap(ctx, clusterName, allocation.ID, slurmAccount(allocation.Name), "", sus); err != nil {
		return fmt.Errorf("set account SU cap: %w", err)
	}
	mappings, err := a.coreService.ListResourceMappingsForAllocation(ctx, allocation.ID)
	if err != nil {
		return fmt.Errorf("list resource mappings: %w", err)
	}
	for _, m := range mappings {
		resource, err := a.coreService.GetComputeClusterResource(ctx, m.ComputeClusterResourceID)
		if err != nil {
			return fmt.Errorf("get compute cluster resource: %w", err)
		}
		if err := a.setResourceCap(ctx, clusterName, allocation, *resource, m.SUAmount); err != nil {
			return fmt.Errorf("set %s account SU cap: %w", resource.Name, err)
		}
	}
	return nil
}

// removeUserFromCluster deletes a deleted account's Slurm user, or only this cluster's associations if the user is on others.
func (a *AssociationSubscriber) removeUserFromCluster(ctx context.Context, csu models.ComputeClusterUser) error {
	cluster, err := a.coreService.GetComputeCluster(ctx, csu.ComputeClusterID)
	if err != nil {
		return fmt.Errorf("get compute cluster: %w", err)
	}
	user := csu.LocalUsername
	assocs, err := a.slurmClient.ListAssociations(client.AssocFilter{User: user})
	if err != nil || len(assocs) == 0 {
		return err
	}
	if !slices.ContainsFunc(assocs, func(x client.Association) bool { return x.Cluster != cluster.Name }) {
		return a.slurmClient.DeleteUser(user)
	}
	// Slurm refuses the default account while others remain, so it goes last.
	for _, x := range assocs {
		if x.Cluster == cluster.Name && x.Account != noAllocation {
			if err := a.slurmClient.DeleteAssociation(client.AssocFilter{Cluster: cluster.Name, Account: x.Account, User: user}); err != nil {
				return err
			}
		}
	}
	return a.slurmClient.DeleteAssociation(client.AssocFilter{Cluster: cluster.Name, Account: noAllocation, User: user})
}

// activeAllocation reports whether an allocation should still grant access.
func activeAllocation(allocation models.ComputeAllocation) bool {
	return allocation.Status == models.ComputeAllocationActive
}

// restoreAssociationsForAllocation re-grants every active member of an
// allocation, for when the allocation becomes usable again. Members whose
// account is not provisioned yet are left to its provision event, the same as on
// first membership.
func (a *AssociationSubscriber) restoreAssociationsForAllocation(ctx context.Context, allocation models.ComputeAllocation) error {
	cluster, err := a.coreService.GetComputeCluster(ctx, allocation.ComputeClusterID)
	if err != nil {
		return fmt.Errorf("get compute cluster: %w", err)
	}
	// First, as a conflict or failed member below leaves the account in use.
	if err := a.takeOverSUCaps(ctx, cluster.Name, allocation); err != nil {
		return err
	}
	if err := a.checkConflict(client.AssocFilter{Cluster: cluster.Name, Account: slurmAccount(allocation.Name)}, ""); err != nil {
		return err
	}
	members, err := a.coreService.ListComputeAllocationMembershipsForAllocation(ctx, allocation.ID)
	if err != nil {
		return fmt.Errorf("list members for allocation: %w", err)
	}
	var failed int
	var paused pausedConflicts
	for _, member := range members {
		if member.MembershipStatus != models.ComputeAllocationMembershipActive {
			continue
		}
		if err := a.upsertAssociationsForMembership(ctx, member.ComputeAllocationMembership); err != nil {
			if errors.Is(err, errNotProvisioned) || paused.add(err) {
				continue
			}
			failed++
			slog.ErrorContext(ctx, "Failed to restore association for member",
				"membership_id", member.ID, "allocation_id", allocation.ID, "error", err)
		}
	}
	// Other failures retry first; conflicts pause the delivery for an admin once only they remain.
	if failed > 0 {
		return fmt.Errorf("%d of %d members could not be restored", failed, len(members))
	}
	if err := paused.err(); err != nil {
		return err
	}
	slog.InfoContext(ctx, "Restored associations for allocation", "account", allocation.Name, "members", len(members))
	return nil
}
