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
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/audit"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/events"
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
		// Members first: SLURM refuses an account QoS list that drops a member's inherited default.
		// A member that cannot be restored does not hold back the account's own QoS and limits.
		restoreErr := a.restoreAssociationsForAllocation(fetchCtx, computeAllocation)
		accountCtx, cancelAccount := context.WithTimeout(ctx, coreCallTimeout)
		defer cancelAccount()
		if err := a.writeAccount(accountCtx, computeAllocation.ID); err != nil {
			// An override covers the members too, so their diffs show beside the account's.
			accountConflict, isAccountConflict := errors.AsType[*events.ConflictError](err)
			if memberConflict, ok := errors.AsType[*events.ConflictError](restoreErr); ok && isAccountConflict {
				err = &events.ConflictError{Diffs: slices.Concat(accountConflict.Diffs, memberConflict.Diffs)}
			}
			slog.ErrorContext(ctx, "Failed to write SLURM account for active allocation", "error", err)
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			a.recordAuditEvent(ctx, "ComputeAllocationUpdateFailed", "compute_allocation", computeAllocation.ID, "Failed to write SLURM account. Error: "+err.Error())
			return err
		}
		if err := restoreErr; err != nil {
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

// writeAccount sets the allocation's QoS and limits on its account association.
// Limits Custos applied before and the allocation leaves out are cleared; an empty QoS leaves SLURM's as is.
func (a *AssociationSubscriber) writeAccount(ctx context.Context, allocationID string) error {
	allocation, err := a.coreService.GetComputeAllocation(ctx, allocationID)
	if err != nil {
		return fmt.Errorf("get compute allocation: %w", err)
	}
	cluster, err := a.coreService.GetComputeCluster(ctx, allocation.ComputeClusterID)
	if err != nil {
		return fmt.Errorf("get compute cluster: %w", err)
	}
	qos, err := a.qosGrants.AllocationQoS(ctx, allocation.ID)
	if err != nil {
		return fmt.Errorf("get allocation qos: %w", err)
	}
	assoc := client.Association{Account: slurmAccount(allocation.Name), Cluster: cluster.Name, QoS: qos, Limits: assocLimits(allocation.ResourceLimits)}
	if err := a.clearDroppedLimits(ctx, &assoc); err != nil {
		return err
	}
	return a.upsertAssociation(ctx, assoc, nil)
}

// handleComputeClusterUpdated sets the cluster's resource limits on its root account association.
func (a *AssociationSubscriber) handleComputeClusterUpdated(ctx context.Context, cluster models.ComputeCluster) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_cluster_update")
	defer span.End()
	span.SetAttributes(attribute.String("slurm.cluster_id", cluster.ID))

	fetchCtx, cancel := context.WithTimeout(ctx, coreCallTimeout)
	defer cancel()

	if err := a.writeRootAccount(fetchCtx, cluster.ID); err != nil {
		slog.ErrorContext(ctx, "Failed to write SLURM root account", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeClusterUpdateFailed", "compute_cluster", cluster.ID, "Failed to write SLURM root account. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeClusterUpdateSucceeded", "compute_cluster", cluster.ID, "Wrote TRES limits on the SLURM root account.")
	return nil
}

// writeRootAccount sets the cluster's resource limits on its root account association, clearing those Custos dropped.
func (a *AssociationSubscriber) writeRootAccount(ctx context.Context, clusterID string) error {
	cluster, err := a.coreService.GetComputeCluster(ctx, clusterID)
	if err != nil {
		return fmt.Errorf("get compute cluster: %w", err)
	}
	assoc := client.Association{Account: "root", Cluster: cluster.Name, Limits: assocLimits(cluster.ResourceLimits)}
	if err := a.clearDroppedLimits(ctx, &assoc); err != nil {
		return err
	}
	return a.upsertAssociation(ctx, assoc, nil)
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
