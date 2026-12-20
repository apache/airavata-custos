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

	"github.com/apache/airavata-custos/internal/audit"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

func (a *AssociationSubscriber) handleComputeAllocationMembershipCreated(ctx context.Context, membership models.ComputeAllocationMembership) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_allocation_membership_create")
	defer span.End()
	// A retried event, or one paused on a conflict, is older than the membership.
	current, err := a.coreService.GetComputeAllocationMembership(ctx, membership.ID)
	if errors.Is(err, service.ErrNotFound) {
		return nil
	} else if err != nil {
		return fmt.Errorf("get compute allocation membership: %w", err)
	}
	membership = *current
	span.SetAttributes(
		attribute.String("slurm.allocation_id", membership.ComputeAllocationID),
		attribute.String("slurm.user_id", membership.UserID),
	)

	slog.InfoContext(ctx, "Received compute allocation membership creation event", "membership", membership)

	// The short timeout bounds the core fetches only; the provisioning
	// wait below runs on its own deadline.
	fetchCtx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()

	allocation, err := a.coreService.GetComputeAllocation(fetchCtx, membership.ComputeAllocationID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get compute allocation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationMembershipCreationFailed", "compute_allocation_membership", membership.ID, "Failed to get compute allocation. Error: "+err.Error())
		return err
	}

	cluster, err := a.coreService.GetComputeCluster(fetchCtx, allocation.ComputeClusterID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get compute cluster", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationMembershipCreationFailed", "compute_allocation_membership", membership.ID, "Failed to get compute cluster. Error: "+err.Error())
		return err
	}
	span.SetAttributes(attribute.String("slurm.cluster_id", cluster.ID))

	if membership.MembershipStatus != models.ComputeAllocationMembershipActive {
		slog.InfoContext(ctx, "Membership not active, writing no association", "membership_id", membership.ID)
		return nil
	}
	// Every path writes through the same function, so a member's record is always built the same way.
	if err := a.upsertAssociationsForMembership(fetchCtx, membership); err != nil {
		if errors.Is(err, errNotProvisioned) {
			// Expected on a first-time account: provisioning is still in
			// flight. The provision event writes it once the account lands.
			slog.InfoContext(ctx, "Cluster account not provisioned yet, leaving the association to its provision event",
				"membership_id", membership.ID, "user_id", membership.UserID)
			return nil
		}
		if errors.Is(err, errConflictHeld) {
			return nil
		}
		slog.ErrorContext(ctx, "Failed to upsert association for membership", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationMembershipCreationFailed", "compute_allocation_membership", membership.ID, "Failed to upsert association. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeAllocationMembershipCreationSucceeded", "compute_allocation_membership", membership.ID, "Successfully upserted association.")
	return nil
}

func (a *AssociationSubscriber) handleComputeAllocationMembershipResourceQuotaCreated(ctx context.Context, quota models.ComputeAllocationMembershipResourceQuota) error {
	return a.writeAssociationForQuota(ctx, quota, "slurm.compute_allocation_membership_resource_quota_create", "Creation")
}

func (a *AssociationSubscriber) handleComputeAllocationMembershipResourceQuotaUpdated(ctx context.Context, quota models.ComputeAllocationMembershipResourceQuota) error {
	return a.writeAssociationForQuota(ctx, quota, "slurm.compute_allocation_membership_resource_quota_update", "Update")
}

func (a *AssociationSubscriber) handleComputeAllocationMembershipResourceQuotaDeleted(ctx context.Context, quota models.ComputeAllocationMembershipResourceQuota) error {
	return a.writeAssociationForQuota(ctx, quota, "slurm.compute_allocation_membership_resource_quota_delete", "Deletion")
}

// writeAssociationForQuota rewrites the member's association after one of their quotas changed.
func (a *AssociationSubscriber) writeAssociationForQuota(ctx context.Context, quota models.ComputeAllocationMembershipResourceQuota, spanName, event string) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, spanName)
	defer span.End()

	slog.InfoContext(ctx, "Received compute allocation membership resource quota creation event", "quota", quota)

	ctx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()
	membership, err := a.coreService.GetComputeAllocationMembership(ctx, quota.ComputeAllocationMembershipID)
	if err != nil {
		slog.ErrorContext(ctx, "Failed to get compute allocation membership for resource quota creation", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationMembershipResourceQuota"+event+"Failed", "compute_allocation_membership_resource_quota", quota.ID, "Failed to get compute allocation membership. Error: "+err.Error())
		return err
	}
	span.SetAttributes(
		attribute.String("slurm.allocation_id", membership.ComputeAllocationID),
		attribute.String("slurm.user_id", membership.UserID),
	)

	if membership.MembershipStatus != models.ComputeAllocationMembershipActive {
		slog.InfoContext(ctx, "Membership not active, writing no association", "membership_id", membership.ID)
		return nil
	}
	// Same single writer as the membership path: it re-reads every quota
	// for this membership, so the record carries the full limit set rather
	// than only this quota's slice.
	if err := a.upsertAssociationsForMembership(ctx, *membership); err != nil {
		if errors.Is(err, errNotProvisioned) {
			slog.InfoContext(ctx, "Cluster account not provisioned yet, leaving the association to its provision event",
				"membership_id", membership.ID, "quota_id", quota.ID)
			return nil
		}
		if errors.Is(err, errConflictHeld) {
			return nil
		}
		slog.ErrorContext(ctx, "Failed to upsert association for membership resource quota", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationMembershipResourceQuota"+event+"Failed", "compute_allocation_membership_resource_quota", quota.ID, "Failed to upsert association. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeAllocationMembershipResourceQuota"+event+"Succeeded", "compute_allocation_membership_resource_quota", quota.ID, "Successfully upserted association.")
	return nil
}

// handleComputeAllocationMembershipUpdated reacts to a membership-changing
// state. Anything other than ACTIVE means the member should no longer be able
// to submit, so the associations go; going back to ACTIVE re-grants them.
func (a *AssociationSubscriber) handleComputeAllocationMembershipUpdated(ctx context.Context, membership models.ComputeAllocationMembership) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_allocation_membership_update")
	defer span.End()
	// A retried event, or one paused on a conflict, is older than the membership.
	current, err := a.coreService.GetComputeAllocationMembership(ctx, membership.ID)
	if errors.Is(err, service.ErrNotFound) {
		return nil
	} else if err != nil {
		return fmt.Errorf("get compute allocation membership: %w", err)
	}
	membership = *current
	span.SetAttributes(
		attribute.String("slurm.allocation_id", membership.ComputeAllocationID),
		attribute.String("slurm.user_id", membership.UserID),
	)

	fetchCtx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()

	if membership.MembershipStatus == models.ComputeAllocationMembershipActive {
		if err := a.upsertAssociationsForMembership(fetchCtx, membership); err != nil {
			if errors.Is(err, errNotProvisioned) {
				slog.InfoContext(ctx, "Cluster account not provisioned yet, leaving the association to its provision event",
					"membership_id", membership.ID)
				return nil
			}
			if errors.Is(err, errConflictHeld) {
				return nil
			}
			slog.ErrorContext(ctx, "Failed to upsert association for reactivated membership", "error", err)
			span.RecordError(err)
			span.SetStatus(codes.Error, err.Error())
			a.recordAuditEvent(ctx, "ComputeAllocationMembershipUpdateFailed", "compute_allocation_membership", membership.ID, "Failed to upsert association. Error: "+err.Error())
			return err
		}
		a.recordAuditEvent(ctx, "ComputeAllocationMembershipUpdateSucceeded", "compute_allocation_membership", membership.ID, "Successfully upserted association.")
		return nil
	}

	if err := a.removeAssociationsForMembership(fetchCtx, membership); err != nil {
		slog.ErrorContext(ctx, "Failed to remove associations for deactivated membership", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationMembershipUpdateFailed", "compute_allocation_membership", membership.ID, "Failed to remove associations. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeAllocationMembershipDeprovisioned", "compute_allocation_membership", membership.ID, "Removed cluster associations for the deactivated membership.")
	return nil
}

// handleComputeAllocationMembershipDeleted removes the member's access
// when the membership row itself goes away.
func (a *AssociationSubscriber) handleComputeAllocationMembershipDeleted(ctx context.Context, membership models.ComputeAllocationMembership) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.compute_allocation_membership_delete")
	defer span.End()
	span.SetAttributes(
		attribute.String("slurm.allocation_id", membership.ComputeAllocationID),
		attribute.String("slurm.user_id", membership.UserID),
	)

	fetchCtx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()

	if err := a.removeAssociationsForMembership(fetchCtx, membership); err != nil {
		slog.ErrorContext(ctx, "Failed to remove associations for deleted membership", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, "ComputeAllocationMembershipDeletionFailed", "compute_allocation_membership", membership.ID, "Failed to remove associations. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, "ComputeAllocationMembershipDeprovisioned", "compute_allocation_membership", membership.ID, "Removed cluster associations for the deleted membership.")
	return nil
}
