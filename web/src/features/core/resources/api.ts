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

import type {
  PostComputeClusterResourcesByIdRatesData,
  PostComputeClusterResourcesData,
} from "@/generated/core/types.gen";
import {
  type ComputeClusterResource,
  type ComputeClusterResourceRate,
  type ComputeClusterResourceSummary,
  zGetComputeClusterResourcesByIdRatesEffectiveResponse,
  zGetComputeClusterResourcesByIdRatesResponse,
  zGetComputeClusterResourcesSummaryResponse,
  zPostComputeClusterResourcesByIdRatesResponse,
  zPostComputeClusterResourcesResponse,
  zPutComputeClusterResourcesByIdResponse,
} from "@/generated/core/zod.gen";
import { apiFetch } from "@/shared/api/client";

export async function listResourceSummaries(): Promise<ComputeClusterResourceSummary[]> {
  const raw = await apiFetch("/compute-cluster-resources/summary");
  return zGetComputeClusterResourcesSummaryResponse.parse(raw) ?? [];
}

export async function listResourceRates(id: string): Promise<ComputeClusterResourceRate[]> {
  const raw = await apiFetch(`/compute-cluster-resources/${id}/rates`);
  return zGetComputeClusterResourcesByIdRatesResponse.parse(raw) ?? [];
}

export async function getEffectiveRate(
  id: string,
  at?: string,
): Promise<ComputeClusterResourceRate> {
  const qs = at ? `?at=${encodeURIComponent(at)}` : "";
  const raw = await apiFetch(`/compute-cluster-resources/${id}/rates/effective${qs}`);
  return zGetComputeClusterResourcesByIdRatesEffectiveResponse.parse(raw);
}

export type CreateResourceRatePayload = Required<
  Pick<
    PostComputeClusterResourcesByIdRatesData["body"],
    "compute_cluster_resource_id" | "rate" | "start_time" | "end_time"
  >
>;

export async function createResourceRate(
  payload: CreateResourceRatePayload,
): Promise<ComputeClusterResourceRate> {
  const raw = await apiFetch(`/compute-cluster-resources/${payload.compute_cluster_resource_id}/rates`, {
    method: "POST",
    body: payload,
  });
  return zPostComputeClusterResourcesByIdRatesResponse.parse(raw);
}

export type CreateResourcePayload = Required<
  Pick<PostComputeClusterResourcesData["body"], "name" | "resource_type" | "compute_cluster_id">
>;

export async function createResource(
  payload: CreateResourcePayload,
): Promise<ComputeClusterResource> {
  const raw = await apiFetch("/compute-cluster-resources", { method: "POST", body: payload });
  return zPostComputeClusterResourcesResponse.parse(raw);
}

export async function updateResource(
  id: string,
  payload: CreateResourcePayload,
): Promise<ComputeClusterResource> {
  const raw = await apiFetch(`/compute-cluster-resources/${id}`, {
    method: "PUT",
    body: payload,
  });
  return zPutComputeClusterResourcesByIdResponse.parse(raw);
}

export async function deleteResource(id: string): Promise<void> {
  await apiFetch(`/compute-cluster-resources/${id}`, { method: "DELETE" });
}
