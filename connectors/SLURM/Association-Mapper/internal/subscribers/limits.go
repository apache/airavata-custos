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
	"maps"
	"slices"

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
	mappings, err := a.coreService.ListResourceMappingsForAllocation(ctx, allocation.ID)
	if err != nil {
		return fmt.Errorf("list resource mappings: %w", err)
	}
	suByResource := make(map[string]int64, len(mappings))
	for _, m := range mappings {
		suByResource[m.ComputeAllocationResourceID] = m.ResourceAmount
	}
	suLimits, err := a.suLimits(ctx, allocation.ID, suByResource)
	if err != nil {
		return err
	}
	qos, err := a.limits.QoSGrant(ctx, allocation.ID)
	if err != nil {
		return fmt.Errorf("get qos grant: %w", err)
	}
	account := client.Association{Account: slurmAccount(allocation.Name), Cluster: cluster.Name, QoS: qos, Limits: assocLimits(resourceLimits, suLimits)}
	if len(qos) > 0 {
		account.DefaultQoS = qos[0] // SLURM refuses a QoS list that leaves out the default QoS.
	}
	return a.upsertAssociation(ctx, account, limits.AllocationScope, allocation.ID)
}

// suLimits caps the TRES of each of the allocation's resources at its SUs in suByResource, as GrpTRESMins at one SU
// per TRES-hour; 0 SUs is a cap of 0. Resources of one TRES share a cap.
func (a *AssociationSubscriber) suLimits(ctx context.Context, allocationID string, suByResource map[string]int64) ([]client.TRES, error) {
	resources, err := a.coreService.ListResourcesForAllocation(ctx, allocationID)
	if err != nil {
		return nil, fmt.Errorf("list resources: %w", err)
	}
	tresOf := make(map[string]string, len(resources))
	for _, r := range resources {
		tresOf[r.ID] = r.ResourceType
	}
	minutes := map[string]int64{}
	for resourceID, su := range suByResource {
		if tres := tresOf[resourceID]; tres != "" {
			minutes[tres] += su * 60
		}
	}
	var suLimits []client.TRES
	for _, tres := range slices.Sorted(maps.Keys(minutes)) {
		suLimits = append(suLimits, tresFor(tres, minutes[tres]))
	}
	return suLimits, nil
}

// assocLimits maps GrpTRES limits and SU caps to SLURM association limits.
func assocLimits(resourceLimits []limits.ResourceLimit, suLimits []client.TRES) client.AssocLimits {
	assoc := client.AssocLimits{GrpTRESMins: suLimits}
	for _, l := range resourceLimits {
		assoc.GrpTRES = append(assoc.GrpTRES, tresFor(l.TRES, *l.GrpTRES))
	}
	return assoc
}
