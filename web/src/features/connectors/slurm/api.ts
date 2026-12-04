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
import {
  type Grants,
  type QoS,
  type QoSInput,
  zGetConnectorsSlurmAllocationsByIdQosResponse,
  zGetConnectorsSlurmClustersByIdQosResponse,
  zPostConnectorsSlurmClustersByIdQosResponse,
  zPutConnectorsSlurmClustersByIdQosByQosIdResponse,
} from "@/generated/slurm/zod.gen";
import { apiFetch } from "@/shared/api/client";

export async function listClusterQoS(clusterId: string): Promise<QoS[]> {
  const raw = await apiFetch(`/connectors/slurm/clusters/${clusterId}/qos`);
  return zGetConnectorsSlurmClustersByIdQosResponse.parse(raw);
}

export async function createClusterQoS(clusterId: string, payload: QoSInput): Promise<QoS> {
  const raw = await apiFetch(`/connectors/slurm/clusters/${clusterId}/qos`, {
    method: "POST",
    body: payload,
  });
  return zPostConnectorsSlurmClustersByIdQosResponse.parse(raw);
}

export async function updateClusterQoS(
  clusterId: string,
  id: string,
  payload: QoSInput,
): Promise<QoS> {
  const raw = await apiFetch(`/connectors/slurm/clusters/${clusterId}/qos/${id}`, {
    method: "PUT",
    body: payload,
  });
  return zPutConnectorsSlurmClustersByIdQosByQosIdResponse.parse(raw);
}

export async function deleteClusterQoS(clusterId: string, id: string): Promise<void> {
  await apiFetch(`/connectors/slurm/clusters/${clusterId}/qos/${id}`, { method: "DELETE" });
}

// The allocation's QoS and each member's own; a member left out inherits the allocation's.
export async function getAllocationQoS(allocationId: string): Promise<Grants> {
  const raw = await apiFetch(`/connectors/slurm/allocations/${allocationId}/qos`);
  return zGetConnectorsSlurmAllocationsByIdQosResponse.parse(raw);
}

export async function setAllocationQoS(allocationId: string, qos: string[]): Promise<void> {
  await apiFetch(`/connectors/slurm/allocations/${allocationId}/qos`, {
    method: "PUT",
    body: { qos },
  });
}

// An empty qos inherits the allocation's.
export async function setMemberQoS(membershipId: string, qos: string[]): Promise<void> {
  await apiFetch(`/connectors/slurm/memberships/${membershipId}/qos`, {
    method: "PUT",
    body: { qos },
  });
}
