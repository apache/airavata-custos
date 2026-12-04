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
"use client";

import type { QoSInput } from "@/generated/slurm/zod.gen";
import { skipToken, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  createClusterQoS,
  deleteClusterQoS,
  getAllocationQoS,
  listClusterQoS,
  setAllocationQoS,
  setMemberQoS,
  updateClusterQoS,
} from "./api";

const slurmKeys = {
  all: ["slurm"] as const,
  clusterQoS: (clusterId: string | undefined) =>
    [...slurmKeys.all, "cluster-qos", clusterId] as const,
  allocationQoS: (allocationId: string) =>
    [...slurmKeys.all, "allocation-qos", allocationId] as const,
};

// Without the connector the routes do not exist, so a query without data means no QoS to show.
const DEFAULTS = { retry: false } as const;

export function useClusterQoS(clusterId: string | undefined) {
  return useQuery({
    queryKey: slurmKeys.clusterQoS(clusterId),
    queryFn: clusterId ? () => listClusterQoS(clusterId) : skipToken,
    ...DEFAULTS,
  });
}

export function useClusterQoSNames(clusterId: string | undefined) {
  return useClusterQoS(clusterId).data?.map((q) => q.name) ?? [];
}

export function useAllocationQoS(allocationId: string) {
  return useQuery({
    queryKey: slurmKeys.allocationQoS(allocationId),
    queryFn: () => getAllocationQoS(allocationId),
    ...DEFAULTS,
  });
}

function useQoSMutation<V, R>(
  invalidates: readonly unknown[],
  mutationFn: (variables: V) => Promise<R>,
) {
  const client = useQueryClient();
  return useMutation({
    mutationFn,
    onSuccess: () => client.invalidateQueries({ queryKey: invalidates }),
  });
}

export const useCreateClusterQoS = (clusterId: string) =>
  useQoSMutation(slurmKeys.clusterQoS(clusterId), (qos: QoSInput) =>
    createClusterQoS(clusterId, qos),
  );

export const useUpdateClusterQoS = (clusterId: string) =>
  useQoSMutation(slurmKeys.clusterQoS(clusterId), ({ id, qos }: { id: string; qos: QoSInput }) =>
    updateClusterQoS(clusterId, id, qos),
  );

export const useDeleteClusterQoS = (clusterId: string) =>
  useQoSMutation(slurmKeys.clusterQoS(clusterId), (id: string) => deleteClusterQoS(clusterId, id));

// A grant changes the QoS allocation counts, so every QoS query refetches.
export const useSetAllocationQoS = (allocationId: string) =>
  useQoSMutation(slurmKeys.all, (qos: string[]) => setAllocationQoS(allocationId, qos));

export const useSetMemberQoS = () =>
  useQoSMutation(slurmKeys.all, ({ membershipId, qos }: { membershipId: string; qos: string[] }) =>
    setMemberQoS(membershipId, qos),
  );
