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
	"cmp"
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

type jobLister interface {
	ListJobs(filter client.JobFilter) ([]client.JobInfo, error)
}

type SlurmMonitor struct {
	slurmClient     jobLister
	eventBus        *events.Bus
	coreService     service.CoreService
	clusterId       string
	pollOverlap     time.Duration
	pollInterval    time.Duration
	pollStep        time.Duration
	lastMonitorTime int64
}

// NewSlurmMonitor: pollStep caps slurmrestd memory, pollOverlap re-scans late jobs (ids overwrite), catchUp starts if no usage.
func NewSlurmMonitor(slurmClient *client.Client, eventBus *events.Bus, coreService service.CoreService, clusterId string, pollOverlap, pollInterval, pollStep, catchUp time.Duration) *SlurmMonitor {
	return &SlurmMonitor{
		slurmClient:     slurmClient,
		eventBus:        eventBus,
		coreService:     coreService,
		clusterId:       clusterId,
		pollOverlap:     pollOverlap,
		pollInterval:    pollInterval,
		pollStep:        pollStep,
		lastMonitorTime: time.Now().Add(-catchUp).Unix(),
	}
}

// resumeFromLastUsage starts polling from the end of the last recorded job.
func (m *SlurmMonitor) resumeFromLastUsage(ctx context.Context) {
	last, err := m.coreService.LatestUsageTimeForCluster(ctx, m.clusterId)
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
	timer := time.NewTimer(m.pollInterval)
	defer timer.Stop()

	slog.Info("Starting SLURM usage monitor", "interval", m.pollInterval, "first_poll_from", time.Unix(m.lastMonitorTime, 0).UTC())
	for {
		select {
		case <-ctx.Done():
			slog.Info("Stopping SLURM usage monitor", "reason", ctx.Err())
			return
		case <-timer.C:
			m.poll(ctx)
			timer.Reset(m.pollInterval)
		}
	}
}

func (m *SlurmMonitor) poll(ctx context.Context) {
	slog.Debug("polling SLURM usage")
	ctx, span := tracing.Start(ctx, "slurm.usage_poll")
	defer span.End()
	setupCtx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()
	cluster, err := m.coreService.GetComputeCluster(setupCtx, m.clusterId)
	if err != nil {
		slog.ErrorContext(ctx, "failed to get compute cluster", "error", err)
		return
	}

	allocations, err := m.coreService.ListComputeAllocationsByCluster(setupCtx, cluster.ID)
	if err != nil {
		slog.ErrorContext(ctx, "failed to list compute allocations", "error", err)
		return
	}

	jobFilter := client.JobFilter{
		StartTime: m.lastMonitorTime - int64(m.pollOverlap.Seconds()),
		EndTime:   min(time.Now().Unix(), m.lastMonitorTime+int64(m.pollStep.Seconds())),
	}
	jobs, err := m.slurmClient.ListJobs(jobFilter)
	if err != nil {
		slog.ErrorContext(ctx, "failed to list SLURM jobs", "error", err)
		return
	}
	m.lastMonitorTime = jobFilter.EndTime

	for _, job := range jobs {
		// Recording a job ending past this window would move the restart cursor over unread time.
		if job.Time.End > jobFilter.EndTime {
			continue
		}
		m.recordJob(ctx, job, cluster, allocations)
	}

	slog.InfoContext(ctx, "successfully polled SLURM usage", "num_allocations", len(allocations), "num_jobs", len(jobs))
}

// allocationForJob returns the allocation to charge a job to. A grant's allocations share one SLURM account,
// so it takes the one whose period holds the job's end time, and the earlier one while a renewal's conflict is undecided.
// A job outside every period goes to the account's latest allocation that has started. A period counts before its
// allocation starts, so a job read again after a handover stays where it was.
func allocationForJob(allocations []models.ComputeAllocation, job client.JobInfo) *models.ComputeAllocation {
	end := time.Unix(job.Time.End, 0)
	var inPeriod, latest *models.ComputeAllocation
	for i, alloc := range allocations {
		// Accounts are created in lowercase
		if !strings.EqualFold(alloc.Name, job.Account) && !strings.EqualFold(client.ChildAccount(alloc.Name, job.Partition), job.Account) {
			continue
		}
		if alloc.Status != models.ComputeAllocationWaiting && (latest == nil || alloc.StartTime.After(latest.StartTime)) {
			latest = &allocations[i]
		}
		if end.Before(alloc.StartTime) || !end.Before(models.EndOfPeriod(alloc.EndTime)) {
			continue
		}
		if inPeriod == nil || alloc.StartTime.Before(inPeriod.StartTime) {
			inPeriod = &allocations[i]
		}
	}
	return cmp.Or(inPeriod, latest)
}

// recordJob writes one usage row for a matched job; returning skips only this
// job so one bad lookup cannot abort the rest of the poll cycle.
func (m *SlurmMonitor) recordJob(ctx context.Context, job client.JobInfo, cluster *models.ComputeCluster, allocations []models.ComputeAllocation) {
	ctx, cancel := context.WithTimeout(ctx, service.CallTimeout)
	defer cancel()
	slog.InfoContext(ctx, "Job object", "job", job)
	alloc := allocationForJob(allocations, job)
	if alloc == nil {
		return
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

	jobId := strconv.FormatInt(job.JobID, 10)
	existing, err := m.coreService.GetComputeAllocationUsageByComputeAllocationIDAndJobID(ctx, alloc.ID, jobId)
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
		JobID:                    jobId,
		ComputeClusterResourceID: resource.ID,
	}

	if existing != nil {
		m.coreService.DeleteComputeAllocationUsage(ctx, existing.ID)
		slog.InfoContext(ctx, "deleted existing compute allocation usage for SLURM job", "job_id", job.JobID, "existing_usage_id", existing.ID)
	}
	m.coreService.CreateComputeAllocationUsage(ctx, usageModel)
}
