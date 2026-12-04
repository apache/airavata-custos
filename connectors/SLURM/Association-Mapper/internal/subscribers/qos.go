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

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/qos"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/audit"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

func (a *AssociationSubscriber) handleQoSCreated(ctx context.Context, qos qos.QoS) error {
	return a.writeQoSAudited(ctx, "create", "SlurmQoSCreation", "Created", qos, func(ctx context.Context) error { return a.createQoS(ctx, qos) })
}

// createQoS writes a new QoS, refusing a name SLURM already has with another description, since Custos does not own that QoS.
// The same description is Custos's own earlier attempt, as on a retry after the write landed.
func (a *AssociationSubscriber) createQoS(ctx context.Context, qos qos.QoS) error {
	existing, err := a.slurmClient.GetQoS(qos.Name)
	if err != nil {
		return fmt.Errorf("get SLURM QoS: %w", err)
	}
	if existing != nil && existing.Description != qos.Description {
		return fmt.Errorf("%w: SLURM already has QoS %q", events.ErrPermanent, qos.Name)
	}
	return a.writeQoS(ctx, qos)
}

func (a *AssociationSubscriber) handleQoSUpdated(ctx context.Context, qos qos.QoS) error {
	return a.writeQoSAudited(ctx, "update", "SlurmQoSUpdate", "Updated", qos, func(ctx context.Context) error { return a.writeQoS(ctx, qos) })
}

func (a *AssociationSubscriber) writeQoSAudited(ctx context.Context, op, auditPrefix, done string, qos qos.QoS, write func(context.Context) error) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.qos_"+op)
	defer span.End()
	span.SetAttributes(attribute.String("slurm.cluster_id", qos.ComputeClusterID), attribute.String("slurm.qos", qos.Name))

	if err := write(ctx); err != nil {
		slog.ErrorContext(ctx, "Failed to "+op+" SLURM QoS", "error", err)
		span.RecordError(err)
		span.SetStatus(codes.Error, err.Error())
		a.recordAuditEvent(ctx, auditPrefix+"Failed", "slurm_qos", qos.ID, "Failed to "+op+" SLURM QoS. Error: "+err.Error())
		return err
	}
	a.recordAuditEvent(ctx, auditPrefix+"Succeeded", "slurm_qos", qos.ID, done+" SLURM QoS "+qos.Name+".")
	return nil
}

func (a *AssociationSubscriber) handleQoSDeleted(ctx context.Context, qos qos.QoS) error {
	return a.writeQoSAudited(ctx, "delete", "SlurmQoSDeletion", "Deleted", qos, func(context.Context) error { return a.slurmClient.DeleteQoS(qos.Name) })
}

// writeQoS upserts the QoS. SLURM merges TRES lists by type, so each limit
// Custos applied before and qos no longer sets is sent with -1 to clear it.
func (a *AssociationSubscriber) writeQoS(ctx context.Context, qos qos.QoS) error {
	current, err := a.slurmClient.GetQoS(qos.Name)
	if err != nil {
		return fmt.Errorf("get SLURM QoS: %w", err)
	}
	var live props
	if current != nil {
		live = qosProps(*current)
	}
	applied, err := a.coreService.GetConnectorAppliedState(ctx, a.name, qosTarget(qos.Name))
	if err != nil {
		return fmt.Errorf("get applied state: %w", err)
	}
	want := client.QoS{
		Name:           qos.Name,
		Description:    qos.Description,
		Priority:       qos.Priority,
		MaxWallPerJob:  qos.MaxWallMinutesPerJob,
		MaxJobsPerUser: qos.MaxJobsPerUser,
	}
	for _, l := range qos.ResourceLimits {
		want.GrpTRES = appendLimit(want.GrpTRES, l.ResourceType, l.Limit)
		want.GrpTRESMins = appendLimit(want.GrpTRESMins, l.ResourceType, l.MaxMinutes)
		want.MaxTRESPerJob = appendLimit(want.MaxTRESPerJob, l.ResourceType, l.MaxPerJob)
		want.MaxTRESPerUser = appendLimit(want.MaxTRESPerUser, l.ResourceType, l.MaxPerUser)
	}
	want.GrpTRES = clearDropped(want.GrpTRES, applied, "GrpTRES")
	want.GrpTRESMins = clearDropped(want.GrpTRESMins, applied, "GrpTRESMins")
	want.MaxTRESPerJob = clearDropped(want.MaxTRESPerJob, applied, "MaxTRESPerJob")
	want.MaxTRESPerUser = clearDropped(want.MaxTRESPerUser, applied, "MaxTRESPerUser")
	tres := slices.Concat(want.GrpTRES, want.GrpTRESMins, want.MaxTRESPerJob, want.MaxTRESPerUser)
	return a.applyChecked(ctx, qosTarget(qos.Name), live, nil, qosProps(want), tres, func() error {
		if err := a.slurmClient.UpsertQoS(want); err != nil {
			return fmt.Errorf("upsert SLURM QoS: %w", err)
		}
		return nil
	})
}

func appendLimit(list []client.TRES, resourceType string, count *int64) []client.TRES {
	if count == nil {
		return list
	}
	return append(list, tresFor(resourceType, *count))
}

// handleAllocationQoSGranted syncs the allocation as it is now; the grant's copy may predate a status change.
func (a *AssociationSubscriber) handleAllocationQoSGranted(ctx context.Context, granted models.ComputeAllocation) error {
	allocation, err := a.coreService.GetComputeAllocation(ctx, granted.ID)
	if errors.Is(err, service.ErrNotFound) {
		return nil // Deleted since; its delete event removes the associations.
	}
	if err != nil {
		return fmt.Errorf("get compute allocation: %w", err)
	}
	return a.handleComputeAllocationUpdated(ctx, *allocation)
}

// handleMembershipQoSGranted syncs the membership as it is now; the grant's copy may predate a status change.
func (a *AssociationSubscriber) handleMembershipQoSGranted(ctx context.Context, granted models.ComputeAllocationMembership) error {
	membership, err := a.coreService.GetComputeAllocationMembership(ctx, granted.ID)
	if errors.Is(err, service.ErrNotFound) {
		return nil // Deleted since; its delete event removes the associations.
	}
	if err != nil {
		return fmt.Errorf("get compute allocation membership: %w", err)
	}
	return a.handleComputeAllocationMembershipUpdated(ctx, *membership)
}
