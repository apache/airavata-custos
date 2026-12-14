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
	"fmt"
	"strings"

	"github.com/apache/airavata-custos/connectors/SLURM/Association-Mapper/internal/limits"
	"github.com/apache/airavata-custos/connectors/SLURM/Rest-Client/pkg/client"
	"github.com/apache/airavata-custos/pkg/models"
)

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
	account := client.Association{Account: slurmAccount(allocation.Name), Cluster: cluster.Name, QoS: qos, Limits: assocLimits(resourceLimits, []client.TRES{{Type: "billing", Count: float64(current.SUAmount * 60)}})}
	if len(qos) > 0 {
		account.DefaultQoS = qos[0] // SLURM refuses a QoS list that leaves out the default QoS.
	}
	return a.slurmClient.UpsertAssociation(account)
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
