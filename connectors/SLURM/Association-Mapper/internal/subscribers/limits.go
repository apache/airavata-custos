// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License. You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied. See the License for the
// specific language governing permissions and limitations
// under the License.

package subscribers

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/limits"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/models"
	"github.com/apache/airavata-custos/pkg/service"
)

// handleAllocationLimitsUpdated writes the account of an active allocation whose limits or QoS changed, as it is now.
func (a *AssociationSubscriber) handleAllocationLimitsUpdated(ctx context.Context, allocation models.ComputeAllocation) error {
	ctx, cancel := context.WithTimeout(ctx, coreCallTimeout)
	defer cancel()
	current, err := a.coreService.GetComputeAllocation(ctx, allocation.ID)
	if errors.Is(err, service.ErrNotFound) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("get compute allocation: %w", err)
	}
	if !activeAllocation(*current) {
		return nil
	}
	return a.writeAccount(ctx, *current)
}

// handleMembershipLimitsUpdated handles the membership as it is now, as a delayed event may predate a status change.
func (a *AssociationSubscriber) handleMembershipLimitsUpdated(ctx context.Context, membership models.ComputeAllocationMembership) error {
	current, err := a.coreService.GetComputeAllocationMembership(ctx, membership.ID)
	if errors.Is(err, service.ErrNotFound) {
		return nil // Its deletion removed the association.
	}
	if err != nil {
		return fmt.Errorf("get compute allocation membership: %w", err)
	}
	return a.handleComputeAllocationMembershipUpdated(ctx, *current)
}

// writeAccount sets the allocation's limits and QoS grant on its account association.
func (a *AssociationSubscriber) writeAccount(ctx context.Context, allocation models.ComputeAllocation) error {
	cluster, err := a.coreService.GetComputeCluster(ctx, allocation.ComputeClusterID)
	if err != nil {
		return fmt.Errorf("get compute cluster: %w", err)
	}
	resourceLimits, err := a.limits.Limits(ctx, limits.AllocationScope, allocation.ID)
	if err != nil {
		return fmt.Errorf("get allocation limits: %w", err)
	}
	// The event's allocation may carry stale SUs; the account's SU cap is the active mappings' sum, 0 during a gap.
	current, err := a.coreService.GetComputeAllocation(ctx, allocation.ID)
	if err != nil {
		return fmt.Errorf("get compute allocation: %w", err)
	}
	qos, err := a.limits.QoSGrant(ctx, allocation.ID)
	if err != nil {
		return fmt.Errorf("get qos grant: %w", err)
	}
	assocs, err := a.slurmClient.ListAssociations(client.AssocFilter{Cluster: cluster.Name, Account: slurmAccount(allocation.Name)})
	if err != nil {
		return fmt.Errorf("list account associations: %w", err)
	}
	suLimits := accountWithSUCap(cluster.Name, slurmAccount(allocation.Name), assocs, current.SUAmount).Limits.GrpTRESMins // Keeps non-billing caps.
	// TODO: an empty grant sends "qos":[], which slurmrestd and slurmdbd ignore, so the account keeps its old QoS.
	// Clearing it needs "qos":[""], which crashes slurmrestd before slurm commit 25f4656890 (26.05.7, 26.11.1); until
	// then a cluster admin runs: sacctmgr -i modify account where name=<account> cluster=<cluster> set qos= defaultqos=-1
	account := client.Association{Account: slurmAccount(allocation.Name), Cluster: cluster.Name, QoS: qos, Limits: assocLimits(resourceLimits, suLimits)}
	if qos == nil {
		account.QoS = []string{}
	}
	if len(qos) > 0 {
		account.DefaultQoS = qos[0] // SLURM refuses a QoS list that leaves out the default QoS.
	}
	return a.upsertAssociation(ctx, account, limits.AllocationScope, allocation.ID, nil)
}

// assocLimits maps GrpTRES limits and SU caps to SLURM association limits; a GRES like "gres/gpu" splits into type and name.
func assocLimits(resourceLimits []limits.ResourceLimit, suLimits []client.TRES) client.AssocLimits {
	assoc := client.AssocLimits{GrpTRESMins: suLimits}
	for _, l := range resourceLimits {
		typ, name, _ := strings.Cut(l.TRES, "/")
		assoc.GrpTRES = append(assoc.GrpTRES, client.TRES{Type: typ, Name: name, Count: float64(*l.GrpTRES)})
	}
	return assoc
}
