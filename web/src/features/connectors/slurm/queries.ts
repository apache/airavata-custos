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

import { skipToken, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  getClusterPartitions,
  getClusterQoS,
  getLimits,
  getQoSGrant,
  type ResourceLimit,
  type SlurmOwner,
  setLimits,
  setQoSGrant,
} from "./api";

export const slurmKeys = {
  all: ["slurm"] as const,
  limits: (owner: SlurmOwner, id: string) => [...slurmKeys.all, owner, id, "limits"] as const,
  qos: (allocationId: string) => [...slurmKeys.all, "allocations", allocationId, "qos"] as const,
  cluster: (clusterId: string, catalog: "qos" | "partitions") =>
    [...slurmKeys.all, "clusters", clusterId, catalog] as const,
};

export function useLimits(owner: SlurmOwner, id: string) {
  return useQuery({ queryKey: slurmKeys.limits(owner, id), queryFn: () => getLimits(owner, id) });
}

export function useSetLimits(owner: SlurmOwner, id: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (limits: ResourceLimit[]) => setLimits(owner, id, limits),
    onSuccess: () => client.invalidateQueries({ queryKey: slurmKeys.all }),
  });
}

export function useQoSGrant(allocationId: string) {
  return useQuery({
    queryKey: slurmKeys.qos(allocationId),
    queryFn: () => getQoSGrant(allocationId),
  });
}

export function useSetQoSGrant(allocationId: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (qos: string[]) => setQoSGrant(allocationId, qos),
    onSuccess: () => client.invalidateQueries({ queryKey: slurmKeys.all }),
  });
}

// useClusterQoS skips the fetch without a cluster, for a user who cannot read clusters.
export function useClusterQoS(clusterId: string | undefined) {
  return useQuery({
    queryKey: slurmKeys.cluster(clusterId ?? "none", "qos"),
    queryFn: clusterId ? () => getClusterQoS(clusterId) : skipToken,
  });
}

export function useClusterPartitions(clusterId: string) {
  return useQuery({
    queryKey: slurmKeys.cluster(clusterId, "partitions"),
    queryFn: () => getClusterPartitions(clusterId),
  });
}
