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
import { type QoS, type QoSInput, zQoSInput, zSetQoSRequestInput } from "@/generated/slurm/zod.gen";
import { http, HttpResponse } from "msw";
import { storedResourceLimits } from "./clusters";

const base = "*/api/v1/connectors/slurm";
const clusterQoS: QoS[] = [];
const allocationQoS: Record<string, string[]> = {};
// Keyed by membership; a member left out inherits the allocation's.
const memberQoS: Record<string, string[]> = {};
let qosSeq = 1;

function qosSettings(body: QoSInput) {
  return {
    description: body.description ?? "",
    priority: body.priority ?? 0,
    max_wall_minutes_per_job: body.max_wall_minutes_per_job ?? null,
    max_jobs_per_user: body.max_jobs_per_user ?? null,
    resource_limits: storedResourceLimits(body.resource_limits).map((l, i) => ({
      ...l,
      max_per_user: body.resource_limits?.[i]?.max_per_user ?? null,
    })),
  };
}

export const slurmHandlers = [
  http.get<{ id: string }>(`${base}/clusters/:id/qos`, ({ params }) =>
    HttpResponse.json(clusterQoS.filter((q) => q.compute_cluster_id === String(params.id))),
  ),

  http.post<{ id: string }>(`${base}/clusters/:id/qos`, async ({ params, request }) => {
    const body = zQoSInput.parse(await request.json());
    const created: QoS = {
      id: `qos-${qosSeq++}`,
      compute_cluster_id: String(params.id),
      name: body.name ?? "",
      ...qosSettings(body),
      allocation_count: 0,
    };
    clusterQoS.push(created);
    return HttpResponse.json(created, { status: 201 });
  }),

  http.put<{ id: string; qosId: string }>(
    `${base}/clusters/:id/qos/:qosId`,
    async ({ params, request }) => {
      const found = clusterQoS.find((q) => q.id === String(params.qosId));
      if (!found) return HttpResponse.json({ error: "qos not found" }, { status: 404 });
      Object.assign(found, qosSettings(zQoSInput.parse(await request.json())));
      return HttpResponse.json(found);
    },
  ),

  http.delete<{ id: string; qosId: string }>(`${base}/clusters/:id/qos/:qosId`, ({ params }) => {
    const idx = clusterQoS.findIndex((q) => q.id === String(params.qosId));
    if (idx === -1) return HttpResponse.json({ error: "qos not found" }, { status: 404 });
    clusterQoS.splice(idx, 1);
    return new HttpResponse(null, { status: 204 });
  }),

  http.get<{ id: string }>(`${base}/allocations/:id/qos`, ({ params }) => {
    const id = String(params.id);
    return HttpResponse.json({ qos: allocationQoS[id] ?? [], members: memberQoS });
  }),

  http.put<{ id: string }>(`${base}/allocations/:id/qos`, async ({ params, request }) => {
    const qos = zSetQoSRequestInput.parse(await request.json()).qos ?? [];
    allocationQoS[String(params.id)] = qos;
    return HttpResponse.json({ qos });
  }),

  http.put<{ id: string }>(`${base}/memberships/:id/qos`, async ({ params, request }) => {
    const qos = zSetQoSRequestInput.parse(await request.json()).qos ?? [];
    if (qos.length) memberQoS[String(params.id)] = qos;
    else delete memberQoS[String(params.id)];
    return HttpResponse.json({ qos });
  }),
];
