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

package smonitor

import (
	"context"
	"log/slog"
	"strconv"
	"strings"
	"time"

	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/internal/tracing"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// PollLookback re-scans jobs slurmdbd records late; a repeat job id replaces its row.
// PollChunk bounds each slurmrestd response, which it builds whole in memory.
var (
	PollInterval    = 30 * time.Second
	PollWindow      = 24 * time.Hour
	PollLookback    = 15 * time.Minute
	PollChunk       = time.Hour
	ChunkInterval   = time.Second
	InitialBackfill = 24 * time.Hour
)

type jobLister interface {
	ListJobs(filter client.JobFilter) ([]client.JobInfo, error)
}

type SlurmMonitor struct {
	slurmClient     jobLister
	eventBus        *events.Bus
	coreService     service.CoreService
	clusterID       string
	lookback        time.Duration
	lastMonitorTime int64
}

func NewSlurmMonitor(slurmClient *client.Client, eventBus *events.Bus, coreService service.CoreService, clusterID string, lookback time.Duration) *SlurmMonitor {
	if lookback <= 0 {
		lookback = PollLookback
	}
	return &SlurmMonitor{
		slurmClient:     slurmClient,
		eventBus:        eventBus,
		coreService:     coreService,
		clusterID:       clusterID,
		lookback:        lookback,
		lastMonitorTime: time.Now().Add(-InitialBackfill).Unix(),
	}
}

// resumeFromLastUsage starts polling from the end of the last recorded job.
func (m *SlurmMonitor) resumeFromLastUsage(ctx context.Context) {
	last, err := m.coreService.LatestUsageTimeForCluster(ctx, m.clusterID)
	if err != nil {
		slog.Warn("could not read the last recorded usage, starting from the default", "error", err)
		return
	}
	if last != nil {
		m.lastMonitorTime = last.Unix()
	}
}

func (m *SlurmMonitor) StartMonitor(ctx context.Context) {
	m.resumeFromLastUsage(ctx)
	// Re-armed after each poll, so a slow poll is never followed by an immediate one.
	timer := time.NewTimer(PollInterval)
	defer timer.Stop()

	slog.Info("Starting SLURM usage monitor", "interval", PollInterval, "first_poll_from", time.Unix(m.lastMonitorTime, 0).UTC())
	for {
		select {
		case <-ctx.Done():
			slog.Info("Stopping SLURM usage monitor", "reason", ctx.Err())
			return
		case <-timer.C:
			m.poll(ctx)
			timer.Reset(PollInterval)
		}
	}
}

func (m *SlurmMonitor) poll(ctx context.Context) {
	slog.Debug("polling SLURM usage")
	ctx, span := tracing.Start(ctx, "slurm.usage_poll")
	defer span.End()
	setupCtx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()
	cluster, err := m.coreService.GetComputeCluster(setupCtx, m.clusterID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to get compute cluster", "error", err)
		return
	}

	allocations, err := m.coreService.ListComputeAllocationsByCluster(setupCtx, cluster.ID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to list compute allocations", "error", err)
		return
	}

	pollEnd := min(time.Now().Unix(), m.lastMonitorTime+int64(PollWindow.Seconds()))
	startTime := m.lastMonitorTime - int64(m.lookback.Seconds())
	// A job spanning several chunks is returned by each; record it once per poll, as one query did.
	recorded := map[int64]struct{}{}
	for {
		jobFilter := client.JobFilter{
			StartTime: startTime,
			EndTime:   min(pollEnd, m.lastMonitorTime+int64(PollChunk.Seconds())),
		}

		jobs, err := m.slurmClient.ListJobs(jobFilter)
		if err != nil {
			slog.ErrorContext(ctx, "failed to list SLURM jobs", "error", err)
			return
		}
		m.lastMonitorTime = jobFilter.EndTime

		recordCtx, recordCancel := context.WithTimeout(ctx, service.CallTimeout)
		for _, job := range jobs {
			if _, ok := recorded[job.JobID]; ok {
				continue
			}
			recorded[job.JobID] = struct{}{}
			m.recordJob(recordCtx, job, cluster, allocations)
		}
		recordCancel()

		if m.lastMonitorTime >= pollEnd {
			break
		}
		startTime = m.lastMonitorTime
		select {
		case <-ctx.Done():
			return
		case <-time.After(ChunkInterval):
		}
	}

	slog.InfoContext(ctx, "successfully polled SLURM usage", "num_allocations", len(allocations), "num_jobs", len(recorded))
}

// recordJob writes one usage row for a matched job; returning skips only this
// job so one bad lookup cannot abort the rest of the poll cycle.
func (m *SlurmMonitor) recordJob(ctx context.Context, job client.JobInfo, cluster *models.ComputeCluster, allocations []models.ComputeAllocation) {
	slog.InfoContext(ctx, "Job object", "job", job)
	// Accounts are created in lowercase
	for _, alloc := range allocations {
		if !strings.EqualFold(alloc.Name, job.Account) {
			continue
		}
		slog.InfoContext(ctx, "found matching compute allocation for SLURM job", "job_id", job.JobID, "allocation_id", alloc.ID)

		user, err := m.coreService.GetComputeClusterUserByClusterAndLocalUsername(ctx, cluster.ID, job.User)
		if err != nil {
			if err == service.ErrNotFound {
				slog.WarnContext(ctx, "compute cluster user not found for SLURM job, skipping usage recording", "local_username", job.User, "cluster_id", cluster.ID)
			} else {
				slog.ErrorContext(ctx, "failed to get compute cluster user", "error", err)
			}
			return
		}

		resource, err := m.coreService.GetComputeClusterResourceByNameAndCluster(ctx, job.Partition, cluster.ID)
		if err != nil {
			if err == service.ErrNotFound {
				slog.WarnContext(ctx, "compute cluster resource not found for SLURM job, skipping usage recording", "resource_name", job.Partition, "cluster_id", cluster.ID)
			} else {
				slog.ErrorContext(ctx, "failed to get compute cluster resource", "error", err)
			}
			return
		}

		jobID := strconv.FormatInt(job.JobID, 10)
		existing, err := m.coreService.GetComputeAllocationUsageByComputeAllocationIDAndJobID(ctx, alloc.ID, jobID)
		if err != nil && err != service.ErrNotFound {
			slog.ErrorContext(ctx, "failed to check for existing compute allocation usage", "error", err)
			return
		}

		jobDurationSec := job.Time.End - job.Time.Start
		if jobDurationSec <= 0 {
			slog.WarnContext(ctx, "SLURM job has non-positive duration, skipping usage recording", "job_id", job.JobID, "duration_seconds", jobDurationSec)
			return
		}

		// Without TRESBillingWeights and PriorityFlags=MAX_TRES on the
		// partition, billing is just the cpu count and this charge is wrong.
		billingAmount := float64(0)
		for _, tres := range job.Tres.Allocated {
			if tres.Type == "billing" {
				billingAmount = tres.Count
			}
		}
		if billingAmount <= 0 {
			slog.WarnContext(ctx, "SLURM job has no billing charge, skipping usage recording", "job_id", job.JobID, "billing", billingAmount)
			return
		}

		// billing is already the whole-job total, so no node multiplier.
		calculatedRawAmount := billingAmount * float64(jobDurationSec) / 3600

		rate, err := m.coreService.GetEffectiveRateForResource(ctx, resource.ID, time.Unix(job.Time.End, 0))
		if err != nil {
			if err == service.ErrNotFound {
				slog.WarnContext(ctx, "no rate covers the job end time, skipping usage recording", "job_id", job.JobID, "resource_id", resource.ID)
			} else {
				slog.ErrorContext(ctx, "failed to get effective rate for resource", "error", err, "job_id", job.JobID, "resource_id", resource.ID)
			}
			return
		}

		usageModel := &models.ComputeAllocationUsage{
			ComputeAllocationID:      alloc.ID,
			UsedRawAmount:            calculatedRawAmount,
			UsedSUAmount:             calculatedRawAmount * rate.Rate,
			CalculatedTime:           time.Unix(job.Time.End, 0),
			UserID:                   user.UserID,
			JobID:                    jobID,
			ComputeClusterResourceID: resource.ID,
		}

		if existing != nil {
			m.coreService.DeleteComputeAllocationUsage(ctx, existing.ID)
			slog.InfoContext(ctx, "deleted existing compute allocation usage for SLURM job", "job_id", job.JobID, "existing_usage_id", existing.ID)
		}
		m.coreService.CreateComputeAllocationUsage(ctx, usageModel)
		return
	}
}
