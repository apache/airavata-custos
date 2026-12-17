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
// SLURM connector limits, QoS grants, and each cluster's QoS and partitions, under /connectors/slurm.

import { z } from "zod";
import { apiFetch } from "@/shared/api/client";

const resourceLimitSchema = z.object({
  tres: z.string(),
  grp_tres: z.number().nullable(),
});
export type ResourceLimit = z.infer<typeof resourceLimitSchema>;

export type SlurmOwner = "allocations" | "memberships";

export async function getLimits(owner: SlurmOwner, id: string): Promise<ResourceLimit[]> {
  return z
    .object({ limits: z.array(resourceLimitSchema) })
    .parse(await apiFetch(`/connectors/slurm/${owner}/${id}/limits`)).limits;
}

export async function setLimits(owner: SlurmOwner, id: string, limits: ResourceLimit[]) {
  await apiFetch(`/connectors/slurm/${owner}/${id}/limits`, { method: "PUT", body: { limits } });
}

export async function getQoSGrant(allocationId: string): Promise<string[]> {
  return z
    .object({ qos: z.array(z.string()) })
    .parse(await apiFetch(`/connectors/slurm/allocations/${allocationId}/qos`)).qos;
}

export async function setQoSGrant(allocationId: string, qos: string[]) {
  await apiFetch(`/connectors/slurm/allocations/${allocationId}/qos`, {
    method: "PUT",
    body: { qos },
  });
}

const qosSchema = z.object({
  name: z.string(),
  description: z.string(),
  flags: z.array(z.string()),
  max_wall_per_job: z.number().nullable(),
});
export type QoS = z.infer<typeof qosSchema>;

const partitionSchema = z.object({
  name: z.string(),
  qos: z.string(),
  state: z.array(z.string()),
  total_nodes: z.number(),
  total_cpus: z.number(),
});
export type Partition = z.infer<typeof partitionSchema>;

export async function getClusterQoS(clusterId: string): Promise<QoS[]> {
  return z
    .object({ qos: z.array(qosSchema) })
    .parse(await apiFetch(`/connectors/slurm/clusters/${clusterId}/qos`)).qos;
}

export async function getClusterPartitions(clusterId: string): Promise<Partition[]> {
  return z
    .object({ partitions: z.array(partitionSchema) })
    .parse(await apiFetch(`/connectors/slurm/clusters/${clusterId}/partitions`)).partitions;
}
