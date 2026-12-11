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
	"fmt"
	"log/slog"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/audit"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/models"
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

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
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

	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if err := a.removeAssociationsForAllocation(fetchCtx, computeAllocation); err != nil {
		slog.ErrorContext(ctx, "Failed to remove associations for deleted allocation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationDeletionFailed", "compute_allocation", computeAllocation.ID, "Failed to remove associations. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeAllocationDeprovisioned", "compute_allocation", computeAllocation.ID, "Removed cluster associations for the deleted allocation.")
	return nil
}

// handleComputeAllocationUpdated keeps cluster access in sync with the
// allocation. An allocation that stops being active loses every association,
// and one that becomes active again has them restored.
func (a *AssociationSubscriber) handleComputeAllocationUpdated(ctx context.Context, computeAllocation models.ComputeAllocation) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_allocation_update")
	defer span.End()
	span.SetAttributes(attribute.String("slurm.allocation_id", computeAllocation.ID))

	fetchCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()

	if activeAllocation(computeAllocation) {
		if err := a.restoreAssociationsForAllocation(fetchCtx, computeAllocation); err != nil {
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
	a.recordAuditEvent(ctx, "ComputeAllocationDeprovisioned", "compute_allocation", computeAllocation.ID, "Removed cluster associations for the deactivated allocation.")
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

// setAccountLimits sets the mapped resource's limits on the allocation's account, or drops them on a deletion.
func (a *AssociationSubscriber) setAccountLimits(ctx context.Context, mapping models.ComputeAllocationResourceMapping, spanName, event string) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, spanName)
	defer span.End()
	span.SetAttributes(attribute.String("slurm.allocation_id", mapping.ComputeAllocationID))

	slog.InfoContext(ctx, "Received compute allocation resource mapping creation event", "mapping", mapping)

	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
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

	resource, err := a.coreService.GetComputeAllocationResource(ctx, mapping.ComputeAllocationResourceID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get compute allocation resource for resource mapping creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to get compute allocation resource. Error: "+err.Error())
		return err
	}

	grpTres := []client.TRES{}

	if mapping.ResourceAmount > 0 {

		if resource.ResourceType == "" {
			slog.ErrorContext(ctx, "Resource type is empty for resource mapping creation", "mapping", mapping)
			span.SetStatus(codes.Error, "resource type is empty")
			a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Resource type is empty for resource mapping")
			return errEmptyResourceType
		}

		grpTres = append(grpTres, tresFor(resource.ResourceType, mapping.ResourceAmount))
	}

	grpTresMins := []client.TRES{}
	if mapping.ResourceTime > 0 {

		if resource.ResourceType == "" {
			slog.ErrorContext(ctx, "Resource type is empty for resource mapping creation", "mapping", mapping)
			span.SetStatus(codes.Error, "resource type is empty")
			a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Resource type is empty for resource mapping")
			return errEmptyResourceType
		}

		grpTresMins = append(grpTresMins, tresFor(resource.ResourceType, mapping.ResourceTime))
	}

	// Slurm clears a limit left out of the write, so the account's limits for other resources are carried over.
	// A deletion drops the mapped resource's limit, unless it is not what the mapping set.
	current, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: cluster.Name, Account: slurmAccount(allocation.Name)})
	deleted, mapped := event == "Deletion", tresFor(resource.ResourceType, 0)
	if deleted {
		grpTres, grpTresMins = grpTres[:0], grpTresMins[:0]
	}
	for _, x := range current {
		if x.User != "" || x.Partition != "" {
			continue
		}
		for _, t := range x.Limits.GrpTRES {
			if t.Type != mapped.Type || t.Name != mapped.Name {
				grpTres = append(grpTres, t)
			} else if deleted && t.Count != float64(mapping.ResourceAmount) {
				err = fmt.Errorf("%w: account limit for %s is not %d", errConflict, resource.ResourceType, mapping.ResourceAmount)
			}
		}
		for _, t := range x.Limits.GrpTRESMins {
			if t.Type != mapped.Type || t.Name != mapped.Name {
				grpTresMins = append(grpTresMins, t)
			} else if deleted && t.Count != float64(mapping.ResourceTime) {
				err = fmt.Errorf("%w: account limit for %s is not %d", errConflict, resource.ResourceType, mapping.ResourceTime)
			}
		}
	}
	if err != nil {
		slog.ErrorContext(ctx, "Failed to check account limits for resource mapping", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to check account limits. Error: "+err.Error())
		return err
	}

	limits := client.AssocLimits{
		GrpTRES:     grpTres,
		GrpTRESMins: grpTresMins,
	}

	association := client.Association{
		Account: slurmAccount(allocation.Name),
		Cluster: cluster.Name,
		Limits:  limits,
	}

	err = a.slurmClient.UpsertAssociation(association)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to upsert association for compute allocation resource mapping creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to upsert association. Error: "+err.Error())
		return err
	} else {
		slog.InfoContext(ctx, "Successfully upserted association for compute allocation resource mapping creation", "association", association)
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Succeeded", "compute_allocation_resource_mapping", mapping.ID, "Successfully upserted association for compute allocation resource mapping")
	}
	return nil
}

func (a *AssociationSubscriber) handleComputeClusterUserDeleted(ctx context.Context, csu models.ComputeClusterUser) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_cluster_user_delete")
	defer span.End()
	span.SetAttributes(attribute.String("slurm.user_id", csu.UserID))

	fetchCtx, cancel := context.WithTimeout(ctx, coreCallTimeout)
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
	memberships, err := a.coreService.ListAllocationsForUser(ctx, csu.UserID)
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
		if err = a.upsertAssociationsForMembership(ctx, membership); err != nil {
			break
		}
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
