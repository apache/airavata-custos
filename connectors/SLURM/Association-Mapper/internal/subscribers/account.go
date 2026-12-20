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

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/audit"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

func (a *AssociationSubscriber) handleComputeAllocationCreated(ctx context.Context, computeAllocation models.ComputeAllocation) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_allocation_create")
	defer span.End()
	span.SetAttributes(
		attribute.String("slurm.allocation_id", computeAllocation.ID),
		attribute.String("slurm.cluster_id", computeAllocation.ComputeClusterID),
	)

	slog.InfoContext(ctx, "Received compute allocation creation event", "account", computeAllocation)

	ctx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()

	cluster, err := a.coreService.GetComputeCluster(ctx, computeAllocation.ComputeClusterID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get compute cluster for allocation creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationCreationFailed", "compute_allocation", computeAllocation.ID, "Failed to get compute cluster. Error: "+err.Error())
		return err
	}

	project, err := a.coreService.GetProject(ctx, computeAllocation.ProjectID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get project for allocation creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationCreationFailed", "compute_allocation", computeAllocation.ID, "Failed to get project. Error: "+err.Error())
		return err
	}

	pi, err := a.coreService.GetUser(ctx, project.ProjectPIID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get project PI for allocation creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationCreationFailed", "compute_allocation", computeAllocation.ID, "Failed to get project PI. Error: "+err.Error())
		return err
	}

	organization, err := a.coreService.GetOrganization(ctx, pi.OrganizationID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get organization for allocation creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationCreationFailed", "compute_allocation", computeAllocation.ID, "Failed to get organization. Error: "+err.Error())
		return err
	}

	account := client.Account{
		Name:         slurmAccount(computeAllocation.Name),
		Description:  computeAllocation.Name,
		Organization: organization.Name,
	}

	err = a.slurmClient.CreateAccount(account, cluster.Name) // TODO: where to get cluster name from?
	if err != nil {
		slog.ErrorContext(ctx, "Failed to create SLURM account", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationCreationFailed", "compute_allocation", computeAllocation.ID, "Failed to create SLURM account. Error: "+err.Error())
		return err
	}

	a.recordAuditEvent(ctx, "ComputeAllocationCreationSucceeded", "compute_allocation", computeAllocation.ID, "Successfully created SLURM account for compute allocation.")
	slog.InfoContext(ctx, "Successfully created SLURM account for compute allocation", "account", account)
	return nil
}

// handleComputeAllocationDeleted revokes every member's access when the
// allocation is deleted. The Slurm account is left in place so its job history
// stays attributable.
func (a *AssociationSubscriber) handleComputeAllocationDeleted(ctx context.Context, computeAllocation models.ComputeAllocation) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_allocation_delete")
	defer span.End()
	span.SetAttributes(attribute.String("slurm.allocation_id", computeAllocation.ID))

	fetchCtx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()

	if err := a.removeAssociationsForAllocation(fetchCtx, computeAllocation); err != nil {
		slog.ErrorContext(ctx, "Failed to remove associations for deleted allocation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationDeletionFailed", "compute_allocation", computeAllocation.ID, "Failed to remove associations. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeAllocationDeprovisioned", "compute_allocation", computeAllocation.ID, "The deleted allocation no longer grants cluster access.")
	return nil
}

// handleComputeAllocationUpdated keeps cluster access in sync with the
// allocation. One that starts or turns active again gets its caps and
// associations, and one that stops being active loses its associations.
func (a *AssociationSubscriber) handleComputeAllocationUpdated(ctx context.Context, computeAllocation models.ComputeAllocation) error {
	// A retried event is older than the allocation, and a handover may have passed since.
	current, err := a.coreService.GetComputeAllocation(ctx, computeAllocation.ID)
	if errors.Is(err, service.ErrNotFound) {
		return nil
	} else if err != nil {
		return fmt.Errorf("get compute allocation: %w", err)
	}
	computeAllocation = *current
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_allocation_update")
	defer span.End()
	span.SetAttributes(attribute.String("slurm.allocation_id", computeAllocation.ID))

	fetchCtx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()

	if activeAllocation(computeAllocation) {
		if err := a.restoreAssociationsForAllocation(fetchCtx, computeAllocation); errors.Is(err, errConflictHeld) {
			return nil
		} else if err != nil {
			slog.ErrorContext(ctx, "Failed to restore associations for reactivated allocation", "error", err)
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			a.recordAuditEvent(ctx, "ComputeAllocationUpdateFailed", "compute_allocation", computeAllocation.ID, "Failed to restore associations. Error: "+err.Error())
			return err
		}
		a.recordAuditEvent(ctx, "ComputeAllocationProvisioned", "compute_allocation", computeAllocation.ID, "Restored cluster associations for the active allocation.")
		return nil
	}

	if err := a.removeAssociationsForAllocation(fetchCtx, computeAllocation); err != nil {
		slog.ErrorContext(ctx, "Failed to remove associations for deactivated allocation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationUpdateFailed", "compute_allocation", computeAllocation.ID, "Failed to remove associations. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeAllocationDeprovisioned", "compute_allocation", computeAllocation.ID, "The allocation no longer grants cluster access.")
	return nil
}

func (a *AssociationSubscriber) handleComputeAllocationResourceMappingCreated(ctx context.Context, mapping models.ComputeAllocationResourceMapping) error {
	return a.setAccountLimits(ctx, mapping, "slurm.compute_allocation_resource_mapping_create", "Creation")
}

func (a *AssociationSubscriber) handleComputeAllocationResourceMappingUpdated(ctx context.Context, mapping models.ComputeAllocationResourceMapping) error {
	return a.setAccountLimits(ctx, mapping, "slurm.compute_allocation_resource_mapping_update", "Update")
}

func (a *AssociationSubscriber) handleComputeAllocationResourceMappingDeleted(ctx context.Context, mapping models.ComputeAllocationResourceMapping) error {
	return a.setAccountLimits(ctx, mapping, "slurm.compute_allocation_resource_mapping_delete", "Deletion")
}

// setAccountLimits sets the mapped resource's child account and its SU cap, or revokes the account's members once it is unmapped.
func (a *AssociationSubscriber) setAccountLimits(ctx context.Context, mapping models.ComputeAllocationResourceMapping, spanName, event string) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, spanName)
	defer span.End()
	span.SetAttributes(attribute.String("slurm.allocation_id", mapping.ComputeAllocationID))

	slog.InfoContext(ctx, "Received compute allocation resource mapping creation event", "mapping", mapping)

	ctx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()

	allocation, err := a.coreService.GetComputeAllocation(ctx, mapping.ComputeAllocationID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get compute allocation for resource mapping creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to get compute allocation. Error: "+err.Error())
		return err
	}

	cluster, err := a.coreService.GetComputeCluster(ctx, allocation.ComputeClusterID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get compute cluster for resource mapping creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to get compute cluster. Error: "+err.Error())
		return err
	}
	span.SetAttributes(attribute.String("slurm.cluster_id", cluster.ID))

	// The account carries the active allocation's cap; a waiting one's is set when it starts.
	if !activeAllocation(*allocation) {
		return nil
	}

	resource, err := a.coreService.GetComputeClusterResource(ctx, mapping.ComputeClusterResourceID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get compute cluster resource for resource mapping", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to get compute cluster resource. Error: "+err.Error())
		return err
	}

	mappings, err := a.coreService.ListResourceMappingsForAllocation(ctx, allocation.ID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to list resource mappings for resource mapping creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to list resource mappings. Error: "+err.Error())
		return err
	}

	// A retried event is older than the mapping, which may have changed, gone or come back since.
	if i := slices.IndexFunc(mappings, func(m models.ComputeAllocationResourceMapping) bool {
		return m.ComputeClusterResourceID == resource.ID
	}); i >= 0 {
		err = a.setResourceCap(ctx, cluster.Name, *allocation, *resource, mappings[i].SUAmount)
	} else {
		err = a.slurmClient.DeleteAssociation(client.AssocFilter{Cluster: cluster.Name, Account: client.ChildAccount(allocation.Name, resource.Name)})
	}
	if err != nil {
		slog.ErrorContext(ctx, "Failed to set account limits for resource mapping", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to set account limits. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Succeeded", "compute_allocation_resource_mapping", mapping.ID, "Successfully upserted association for compute allocation resource mapping")
	return nil
}

// setResourceCap caps the resource's child account, creating it if missing, at the SUs mapped to it.
func (a *AssociationSubscriber) setResourceCap(ctx context.Context, clusterName string, allocation models.ComputeAllocation, resource models.ComputeClusterResource, sus *int64) error {
	account := client.ChildAccount(allocation.Name, resource.Name)
	if err := a.createChildAccount(clusterName, account, slurmAccount(allocation.Name)); err != nil {
		return err
	}
	return a.setSUCap(ctx, clusterName, allocation.ID, account, resource.ID, sus)
}

// setSUCap caps the account at the SUs; resourceID is empty for the allocation's own account.
func (a *AssociationSubscriber) setSUCap(ctx context.Context, clusterName, allocationID, account, resourceID string, sus *int64) error {
	usedBefore, err := a.usedBefore(ctx, allocationID, resourceID, "")
	if err != nil {
		return err
	}
	current, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: clusterName, Account: account})
	if err != nil {
		return fmt.Errorf("list account associations: %w", err)
	}
	// Slurm clears a limit left out of the write, so the account's other limits are carried over.
	limits := client.AssocLimits{GrpTRES: []client.TRES{}, GrpTRESMins: suCap(sus, usedBefore)}
	for _, x := range current {
		if x.User != "" || x.Partition != "" {
			continue
		}
		limits.GrpTRES = append(limits.GrpTRES, x.Limits.GrpTRES...)
		for _, t := range x.Limits.GrpTRESMins {
			if t.Type != "billing" {
				limits.GrpTRESMins = append(limits.GrpTRESMins, t)
			}
		}
	}
	return a.slurmClient.UpsertAssociation(client.Association{Account: account, Cluster: clusterName, Limits: limits})
}

// createChildAccount nests a resource's account under its allocation's account.
func (a *AssociationSubscriber) createChildAccount(clusterName, account, parent string) error {
	return a.slurmClient.CreateAccount(client.Account{Name: account, Description: account, Parent: parent}, clusterName)
}

func (a *AssociationSubscriber) handleComputeClusterUserDeleted(ctx context.Context, csu models.ComputeClusterUser) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_cluster_user_delete")
	defer span.End()
	span.SetAttributes(attribute.String("slurm.user_id", csu.UserID))

	fetchCtx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()

	if err := a.removeUserFromCluster(fetchCtx, csu); err != nil {
		slog.ErrorContext(ctx, "Failed to remove Slurm user for deleted cluster account", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeClusterUserDeletionFailed", "compute_cluster_user", csu.ID, "Failed to remove Slurm user. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeClusterUserDeprovisioned", "compute_cluster_user", csu.ID, "Removed the Slurm user for the deleted cluster account.")
	return nil
}

// handleComputeClusterUserProvisioned writes the associations of the memberships that were waiting for the account.
func (a *AssociationSubscriber) handleComputeClusterUserProvisioned(ctx context.Context, csu models.ComputeClusterUser) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_cluster_user_provision")
	defer span.End()
	span.SetAttributes(attribute.String("slurm.user_id", csu.UserID))

	// An association written before the account reaches the cluster breaks the user's jobs, so the bus retries until the grace has passed.
	if !a.readyForAssociation(csu) {
		return fmt.Errorf("cluster account provisioned too recently to write its associations")
	}
	memberships, err := a.coreService.ListComputeAllocationMembershipsForUser(ctx, csu.UserID)
	var paused pausedConflicts
	for _, membership := range memberships {
		// The user's memberships on other clusters wait for their own account there.
		allocation, aerr := a.coreService.GetComputeAllocation(ctx, membership.ComputeAllocationID)
		if aerr != nil {
			err = aerr
			break
		}
		if allocation.ComputeClusterID != csu.ComputeClusterID {
			continue
		}
		err = a.upsertAssociationsForMembership(ctx, membership)
		if paused.add(err) {
			err = nil
		} else if err != nil {
			break
		}
	}
	// A conflict pauses the delivery only after the user's other memberships are written.
	if err == nil {
		err = paused.err()
	}
	if errors.Is(err, errConflictHeld) {
		return nil
	}
	if err != nil {
		slog.ErrorContext(ctx, "Failed to write associations for provisioned cluster account", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeClusterUserProvisionFailed", "compute_cluster_user", csu.ID, "Failed to write associations. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeClusterUserProvisioned", "compute_cluster_user", csu.ID, "Wrote the associations of the account's memberships.")
	return nil
}
