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

import type { EventDeliveryStatus } from "@/generated/core/zod.gen";
import { skipToken, useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import {
  type ConflictResolution,
  getDelivery,
  getEventGraph,
  getUserName,
  listDeliveries,
  listSubscriptions,
  retryDelivery,
} from "./api";
import type { DeliveryDetail } from "./types";

export const eventKeys = {
  all: ["events"] as const,
  deliveries: (status?: EventDeliveryStatus, subscriber?: string) =>
    [...eventKeys.all, "deliveries", status ?? "ALL", subscriber ?? ""] as const,
  delivery: (id: string) => [...eventKeys.all, "delivery", id] as const,
  subscriptions: () => [...eventKeys.all, "subscriptions"] as const,
  graph: () => [...eventKeys.all, "graph"] as const,
  userName: (id: string) => [...eventKeys.all, "user-name", id] as const,
};

export function useUserName(id: string) {
  return useQuery({
    queryKey: eventKeys.userName(id),
    queryFn: () => getUserName(id),
    enabled: Boolean(id),
    staleTime: Number.POSITIVE_INFINITY,
  });
}

export function useDeliveries(status?: EventDeliveryStatus, subscriber?: string) {
  return useQuery({
    queryKey: eventKeys.deliveries(status, subscriber),
    queryFn: () => listDeliveries(status, subscriber),
    refetchOnWindowFocus: false,
  });
}

export function useDelivery(id: string | undefined) {
  return useQuery({
    queryKey: eventKeys.delivery(id ?? "none"),
    queryFn: id ? () => getDelivery(id) : skipToken,
    refetchOnWindowFocus: false,
  });
}

export function useSubscriptions() {
  return useQuery({
    queryKey: eventKeys.subscriptions(),
    queryFn: listSubscriptions,
    refetchOnWindowFocus: false,
  });
}

export function useRetryDelivery() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({
      id,
      resolve,
      conflict,
    }: {
      id: string;
      resolve?: ConflictResolution | undefined;
      conflict?: DeliveryDetail["conflict"];
    }) => retryDelivery(id, resolve, conflict),
    onSettled: () => client.invalidateQueries({ queryKey: eventKeys.all }),
  });
}

export function useEventGraph() {
  return useQuery({
    queryKey: eventKeys.graph(),
    queryFn: getEventGraph,
    staleTime: Number.POSITIVE_INFINITY,
  });
}
