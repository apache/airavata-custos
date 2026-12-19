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
	if err := requireSlurmAccount(computeAllocation); err != nil {
		return err
	}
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
		Name:         slurmAccount(computeAllocation.ProjectOriginatedID),
		Description:  computeAllocation.ProjectOriginatedID,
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

	if err := a.setSUCap(cluster.Name, account.Name, allocationSUCap(computeAllocation.SUAmount)); err != nil {
		slog.ErrorContext(ctx, "Failed to set SLURM account SU cap", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationCreationFailed", "compute_allocation", computeAllocation.ID, "Failed to set SLURM account SU cap. Error: "+err.Error())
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
	if err := requireSlurmAccount(computeAllocation); err != nil {
		return err
	}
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
	a.recordAuditEvent(ctx, "ComputeAllocationDeprovisioned", "compute_allocation", computeAllocation.ID, "Removed cluster associations for the deleted allocation.")
	return nil
}

// handleComputeAllocationUpdated keeps cluster access in sync with the
// allocation. An allocation that stops being active loses every association,
// and one that becomes active again has them restored.
func (a *AssociationSubscriber) handleComputeAllocationUpdated(ctx context.Context, computeAllocation models.ComputeAllocation) error {
	if err := requireSlurmAccount(computeAllocation); err != nil {
		return err
	}
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_allocation_update")
	defer span.End()
	span.SetAttributes(attribute.String("slurm.allocation_id", computeAllocation.ID))

	fetchCtx, cancel := context.WithTimeout(ctx, service.CallTimeout)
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

// setAccountLimits sets the mapped resource's child account and its SU cap, or revokes its members on a deletion.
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

	resource, err := a.coreService.GetComputeClusterResource(ctx, mapping.ComputeClusterResourceID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get compute cluster resource for resource mapping", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to get compute cluster resource. Error: "+err.Error())
		return err
	}

	// The resource's child account holds its SUs; a deletion revokes the members assigned to it.
	account := childAccount(allocation.ProjectOriginatedID, resource.Name)
	if event == "Deletion" {
		if err = a.checkSUCap(cluster.Name, account, mapping.SUAmount); err == nil {
			err = a.slurmClient.DeleteAssociation(client.AssocFilter{Cluster: cluster.Name, Account: account})
		}
	} else if err = a.createChildAccount(cluster.Name, account, slurmAccount(allocation.ProjectOriginatedID)); err == nil {
		err = a.setSUCap(cluster.Name, account, mapping.SUAmount)
	}
	if err != nil {
		slog.ErrorContext(ctx, "Failed to upsert association for compute allocation resource mapping creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Failed", "compute_allocation_resource_mapping", mapping.ID, "Failed to upsert association. Error: "+err.Error())
		return err
	} else {
		slog.InfoContext(ctx, "Successfully upserted association for compute allocation resource mapping creation", "account", account)
		a.recordAuditEvent(ctx, "ComputeAllocationResourceMapping"+event+"Succeeded", "compute_allocation_resource_mapping", mapping.ID, "Successfully upserted association for compute allocation resource mapping")
	}
	return nil
}

// setSUCap caps the account at the SUs.
func (a *AssociationSubscriber) setSUCap(clusterName, account string, sus *int64) error {
	grpTres := []client.TRES{}
	grpTresMins := suCap(sus)

	// Slurm clears a limit left out of the write, so the account's other limits are carried over.
	current, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: clusterName, Account: account})
	for _, x := range current {
		if x.User != "" || x.Partition != "" {
			continue
		}
		grpTres = append(grpTres, x.Limits.GrpTRES...)
		for _, t := range x.Limits.GrpTRESMins {
			if t.Type != "billing" {
				grpTresMins = append(grpTresMins, t)
			}
		}
	}
	if err != nil {
		return fmt.Errorf("list account associations: %w", err)
	}

	limits := client.AssocLimits{
		GrpTRES:     grpTres,
		GrpTRESMins: grpTresMins,
	}

	association := client.Association{
		Account: account,
		Cluster: clusterName,
		Limits:  limits,
	}

	return a.slurmClient.UpsertAssociation(association)
}

// checkSUCap fails with errConflict when the account's SU cap is not the SUs Custos set.
func (a *AssociationSubscriber) checkSUCap(clusterName, account string, sus *int64) error {
	current, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: clusterName, Account: account})
	if err != nil {
		return fmt.Errorf("list account associations: %w", err)
	}
	for _, x := range current {
		if x.User != "" || x.Partition != "" {
			continue
		}
		if got := capOf(x.Limits.GrpTRESMins); !slices.Equal(got, suCap(sus)) {
			return fmt.Errorf("%w: account SU cap is %v, not %v", errConflict, got, suCap(sus))
		}
	}
	return nil
}

// capOf keeps the billing limit of an association's limits, the one suCap writes.
func capOf(limits []client.TRES) []client.TRES {
	return slices.DeleteFunc(slices.Clone(limits), func(t client.TRES) bool { return t.Type != "billing" })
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
