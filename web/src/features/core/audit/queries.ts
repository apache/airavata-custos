/**
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */

"use client";

import { MINUTE_MS } from "@/lib/time";
import { getLastTraceId, subscribeLastTraceId } from "@/shared/api/last-trace-id";
import { skipToken, useQuery } from "@tanstack/react-query";
import * as React from "react";
import { type TraceListFilters, getTrace, listAuditSources, listTraces } from "./api";
import { useLastTraceContext } from "./components/LastTraceProvider";

const SOURCES_STALE_TIME = 5 * MINUTE_MS;
const SOURCES_GC_TIME = 30 * MINUTE_MS;

export const traceKeys = {
  all: ["traces"] as const,
  lists: () => [...traceKeys.all, "list"] as const,
  list: (filters: TraceListFilters) => [...traceKeys.lists(), filters] as const,
  details: () => [...traceKeys.all, "detail"] as const,
  detail: (id: string) => [...traceKeys.details(), id] as const,
  sources: () => [...traceKeys.all, "sources"] as const,
};

export function useTraces(filters: TraceListFilters = {}, options?: { enabled?: boolean }) {
  return useQuery({
    queryKey: traceKeys.list(filters),
    queryFn: () => listTraces(filters),
    enabled: options?.enabled ?? true,
  });
}

export function useTrace(id: string | undefined) {
  return useQuery({
    queryKey: id ? traceKeys.detail(id) : [...traceKeys.details(), "none"],
    queryFn: id ? () => getTrace(id) : skipToken,
  });
}

export function useAuditSources() {
  return useQuery({
    queryKey: traceKeys.sources(),
    queryFn: listAuditSources,
    staleTime: SOURCES_STALE_TIME,
    gcTime: SOURCES_GC_TIME,
  });
}

// Prefers LastTraceProvider's context value; falls back to a singleton
// subscription so consumers rendered outside the provider still observe updates.
export function useLastTraceId(): string | null {
  const fromContext = useLastTraceContext();
  const [traceId, setTraceId] = React.useState<string | null>(() => fromContext ?? null);
  React.useEffect(() => {
    if (fromContext !== undefined) return;
    setTraceId(getLastTraceId());
    return subscribeLastTraceId(setTraceId);
  }, [fromContext]);
  return fromContext ?? traceId;
}
