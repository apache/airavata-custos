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
// SLURM connector limits and QoS grants, under /connectors/slurm.

import { z } from "zod";
import { apiFetch } from "@/shared/api/client";

const resourceLimitSchema = z.object({
  tres: z.string(),
  grp_tres: z.number().nullable(),
});
export type ResourceLimit = z.infer<typeof resourceLimitSchema>;

// The owner kinds the limit routes take.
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
