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

import clusterAccountsFixture from "@/features/core/cluster-accounts/__fixtures__/cluster-accounts.json";
import clusterUsersFixture from "@/features/core/clusters/__fixtures__/cluster-users.json";
import clustersFixture from "@/features/core/clusters/__fixtures__/clusters.json";
import projects from "@/features/core/projects/__fixtures__/projects.json";
import {
  type ResourceLimit,
  type ResourceLimitInput,
  zClusterAccountResponse,
  zComputeCluster,
  zComputeClusterUser,
  zDenyClusterAccountRequest,
} from "@/generated/core/zod.gen";
import { http, HttpResponse } from "msw";
import { z } from "zod";
import { matchesDirectoryFilter } from "./users";

const clusters = z.array(zComputeCluster).parse(clustersFixture);
const clusterUsers = z.array(zComputeClusterUser).parse(clusterUsersFixture);
const clusterAccounts = z.array(zClusterAccountResponse).parse(clusterAccountsFixture);

// A request's resource limits as the server returns them, unset counts null.
export const storedResourceLimits = (
  limits: Array<ResourceLimit | ResourceLimitInput> | undefined,
): ResourceLimit[] =>
  (limits ?? []).map((l) => ({
    resource_type: l.resource_type ?? "",
    limit: l.limit ?? null,
    max_minutes: l.max_minutes ?? null,
    max_per_job: l.max_per_job ?? null,
  }));

// The limits a resource-limits request sets; it leaves unset counts out.
export const requestedResourceLimits = async (request: Request) =>
  storedResourceLimits(
    ((await request.json()) as { resource_limits?: ResourceLimitInput[] }).resource_limits,
  );

export const clustersHandlers = [
  http.get("*/api/v1/compute-clusters", () => HttpResponse.json(clusters)),

  http.get("*/api/v1/compute-cluster-users", ({ request }) => {
    const url = new URL(request.url);
    const status = url.searchParams.get("approval_status");
    const q = url.searchParams.get("q")?.toLowerCase() ?? "";
    const rows = clusterAccounts.filter((a) => {
      if (status && a.approval_status !== status) return false;
      if (!matchesDirectoryFilter(a.user_id, url.searchParams)) return false;
      const title = projects.find((p) => p.id === a.project_id)?.title ?? "";
      const hay = [a.display_name, a.email, a.local_username, a.allocation_name, title];
      return hay.join(" ").toLowerCase().includes(q);
    });
    return HttpResponse.json({ items: rows, total: rows.length });
  }),

  http.post<{ id: string }>("*/api/v1/compute-cluster-users/:id/approve", ({ params }) => {
    const found = clusterAccounts.find((a) => a.id === String(params.id));
    if (!found) return HttpResponse.json({ error: "cluster user not found" }, { status: 404 });
    if (found.approval_status === "APPROVED") {
      return HttpResponse.json({ error: "already approved" }, { status: 409 });
    }
    found.approval_status = "APPROVED";
    found.reviewed_at = new Date().toISOString();
    found.reviewed_by = "user-admin";
    found.reviewer_name = "Pat Admin";
    found.review_note = undefined;
    return HttpResponse.json(found);
  }),

  http.post<{ id: string }>(
    "*/api/v1/compute-cluster-users/:id/deny",
    async ({ params, request }) => {
      const found = clusterAccounts.find((a) => a.id === String(params.id));
      if (!found) return HttpResponse.json({ error: "cluster user not found" }, { status: 404 });
      if (found.approval_status !== "PENDING") {
        return HttpResponse.json({ error: "already reviewed" }, { status: 409 });
      }
      const body = zDenyClusterAccountRequest.parse(await request.json().catch(() => ({})));
      if (!body.note?.trim()) {
        return HttpResponse.json({ error: "a reason is required to deny" }, { status: 400 });
      }
      found.approval_status = "DENIED";
      found.reviewed_at = new Date().toISOString();
      found.reviewed_by = "user-admin";
      found.reviewer_name = "Pat Admin";
      found.review_note = body.note.trim();
      return HttpResponse.json(found);
    },
  ),

  http.get<{ id: string }>("*/api/v1/compute-clusters/:id", ({ params }) => {
    const id = String(params.id);
    const found = clusters.find((c) => c.id === id);
    if (!found) return HttpResponse.json({ error: "cluster not found" }, { status: 404 });
    return HttpResponse.json(found);
  }),

  http.get<{ id: string }>("*/api/v1/compute-clusters/:id/users", ({ params }) => {
    const id = String(params.id);
    return HttpResponse.json(clusterUsers.filter((u) => u.compute_cluster_id === id));
  }),

  http.put<{ id: string }>(
    "*/api/v1/compute-clusters/:id/resource-limits",
    async ({ params, request }) => {
      const found = clusters.find((c) => c.id === String(params.id));
      if (!found) return HttpResponse.json({ error: "cluster not found" }, { status: 404 });
      found.resource_limits = await requestedResourceLimits(request);
      return HttpResponse.json(found);
    },
  ),

  http.get<{ id: string }>("*/api/v1/users/:id/compute-cluster-users", ({ params }) => {
    const id = String(params.id);
    return HttpResponse.json(clusterUsers.filter((u) => u.user_id === id));
  }),
];
