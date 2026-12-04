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

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/qos"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/audit"
	"github.com/apache/airavata-custos/internal/tracing"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
)

func (a *AssociationSubscriber) handleQoSCreated(ctx context.Context, qos qos.QoS) error {
	return a.writeQoSAudited(ctx, "create", "SlurmQoSCreation", "Created", qos, func() error { return a.writeQoS(qos) })
}

func (a *AssociationSubscriber) handleQoSUpdated(ctx context.Context, qos qos.QoS) error {
	return a.writeQoSAudited(ctx, "update", "SlurmQoSUpdate", "Updated", qos, func() error { return a.writeQoS(qos) })
}

func (a *AssociationSubscriber) writeQoSAudited(ctx context.Context, op, auditPrefix, done string, qos qos.QoS, write func() error) error {
	ctx = audit.WithSource(ctx, "slurm")
	ctx, span := tracing.Start(ctx, "slurm.qos_"+op)
	defer span.End()
	span.SetAttributes(attribute.String("slurm.cluster_id", qos.ComputeClusterID), attribute.String("slurm.qos", qos.Name))

	if err := write(); err != nil {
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
	return a.writeQoSAudited(ctx, "delete", "SlurmQoSDeletion", "Deleted", qos, func() error { return a.slurmClient.DeleteQoS(qos.Name) })
}

// writeQoS upserts the QoS. SLURM merges TRES lists by type, so each TRES it
// limits that qos no longer does is sent with -1 to clear it.
func (a *AssociationSubscriber) writeQoS(qos qos.QoS) error {
	current, err := a.slurmClient.GetQoS(qos.Name)
	if err != nil {
		return fmt.Errorf("get SLURM QoS: %w", err)
	}
	if current == nil {
		current = &client.QoS{}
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
	want.GrpTRES = clearUnlisted(want.GrpTRES, current.GrpTRES)
	want.GrpTRESMins = clearUnlisted(want.GrpTRESMins, current.GrpTRESMins)
	want.MaxTRESPerJob = clearUnlisted(want.MaxTRESPerJob, current.MaxTRESPerJob)
	want.MaxTRESPerUser = clearUnlisted(want.MaxTRESPerUser, current.MaxTRESPerUser)
	if err := a.slurmClient.UpsertQoS(want); err != nil {
		return fmt.Errorf("upsert SLURM QoS: %w", err)
	}
	return nil
}

func appendLimit(list []client.TRES, resourceType string, count *int64) []client.TRES {
	if count == nil {
		return list
	}
	return append(list, tresFor(resourceType, *count))
}
