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

import ratesFixture from "@/features/core/resources/__fixtures__/rates.json";
import resourcesFixture from "@/features/core/resources/__fixtures__/resources.json";
import {
  type ComputeAllocationResourceRate,
  zComputeAllocationResource,
  zComputeAllocationResourceRate,
  zPostComputeAllocationResourcesByIdRatesBody,
} from "@/generated/core/zod.gen";
import { http, HttpResponse } from "msw";
import { z } from "zod";

export const resources = z.array(zComputeAllocationResource).parse(resourcesFixture);
const rates = z.array(zComputeAllocationResourceRate).parse(ratesFixture);

function ratesFor(resourceId: string): ComputeAllocationResourceRate[] {
  return rates.filter((r) => r.compute_allocation_resource_id === resourceId);
}

// Allocation aggregates per resource; rate_count derives from live rate state.
const ALLOCATION_AGGREGATES: Record<
  string,
  { allocation_count: number; total_allocated: number; total_used_su: number }
> = {
  "res-a-cpu": { allocation_count: 3, total_allocated: 500000, total_used_su: 312400 },
  "res-a-gpu": { allocation_count: 2, total_allocated: 40000, total_used_su: 45100 },
};

export const resourcesHandlers = [
  http.get("*/api/v1/compute-allocation-resources", () => HttpResponse.json(resources)),

  http.get("*/api/v1/compute-allocation-resources/summary", () =>
    HttpResponse.json(
      resources.map((r) => ({
        ...r,
        ...(ALLOCATION_AGGREGATES[r.id] ?? {
          allocation_count: 0,
          total_allocated: 0,
          total_used_su: 0,
        }),
        rate_count: ratesFor(r.id).length,
      })),
    ),
  ),

  http.get<{ id: string }>(
    "*/api/v1/compute-allocation-resources/:id/rates/effective",
    ({ params, request }) => {
      const id = String(params.id);
      const at = new URL(request.url).searchParams.get("at");
      const now = at ? new Date(at).getTime() : Date.now();
      const active = ratesFor(id).find(
        (r) => now >= new Date(r.start_time).getTime() && now < new Date(r.end_time).getTime(),
      );
      if (!active) return HttpResponse.json({ error: "no effective rate" }, { status: 404 });
      return HttpResponse.json(active);
    },
  ),

  http.get<{ id: string }>("*/api/v1/compute-allocation-resources/:id/rates", ({ params }) => {
    const id = String(params.id);
    return HttpResponse.json(ratesFor(id));
  }),

  http.post("*/api/v1/compute-allocation-resources/:id/rates", async ({ request }) => {
    const body = zPostComputeAllocationResourcesByIdRatesBody.parse(await request.json());
    const created: ComputeAllocationResourceRate = {
      id: `rate-${Date.now()}`,
      compute_allocation_resource_id: String(body.compute_allocation_resource_id),
      rate: Number(body.rate),
      start_time: String(body.start_time),
      end_time: String(body.end_time),
    };
    rates.push(created);
    return HttpResponse.json(created, { status: 201 });
  }),
];
