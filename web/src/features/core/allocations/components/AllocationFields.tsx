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

import { useClusters } from "@/features/core/clusters/queries";
import type { ComputeAllocation } from "@/generated/core/zod.gen";
import { Input } from "@/shared/ui/input";
import { Label } from "@/shared/ui/label";
import * as React from "react";
import { ResourcePicker, type ResourceSUs } from "./ResourcePicker";

export type AllocationDraft = {
  name: string;
  clusterId: string;
  sus: ResourceSUs;
  start: string;
  end: string;
  resourceIds: string[];
};

// Periods are UTC calendar days, stored at 00:00Z, so a date reads the same in every time zone.
const isoDate = (d: Date) => d.toISOString().slice(0, 10);
const startOfDay = (day: string) => `${day}T00:00:00.000Z`;

// Resources attach for a period; the allocation's own dates derive from its resources' periods.
type ResourcePeriod = Pick<AllocationDraft, "start" | "end">;

// The allocation's period when it has one, else a year from today.
export const defaultResourcePeriod = (allocation?: ComputeAllocation): ResourcePeriod => {
  if (allocation?.start_time && allocation.end_time) {
    return {
      start: isoDate(new Date(allocation.start_time)),
      end: isoDate(new Date(allocation.end_time)),
    };
  }
  const start = new Date();
  const end = new Date(start);
  end.setUTCFullYear(end.getUTCFullYear() + 1);
  return { start: isoDate(start), end: isoDate(end) };
};

export const emptyAllocationDraft = (): AllocationDraft => ({
  name: "",
  clusterId: "",
  sus: {},
  ...defaultResourcePeriod(),
  resourceIds: [],
});

export const isPeriodReady = (p: ResourcePeriod) => Boolean(p.start && p.end && p.start < p.end);

export const periodPayload = (p: ResourcePeriod) => ({
  start_time: startOfDay(p.start),
  end_time: startOfDay(p.end),
});

// Whether each resource being attached has whole, non-negative SUs.
export const areSUsReady = (resourceIds: string[], sus: ResourceSUs) =>
  resourceIds.every((id) => sus[id] !== undefined && /^\d+$/.test(sus[id]));

export const suAmountsPayload = (resourceIds: string[], sus: ResourceSUs) =>
  Object.fromEntries(resourceIds.map((id) => [id, Number(sus[id])]));

export const isDraftReady = (d: AllocationDraft) =>
  Boolean(
    d.name.trim() &&
      d.clusterId &&
      (d.resourceIds.length === 0 || (isPeriodReady(d) && areSUsReady(d.resourceIds, d.sus))),
  );

export const draftPayload = (projectId: string, d: AllocationDraft) => ({
  project_id: projectId,
  name: d.name.trim(),
  compute_cluster_id: d.clusterId,
  resources: {
    resource_ids: d.resourceIds,
    su_amounts: suAmountsPayload(d.resourceIds, d.sus),
    ...periodPayload(d),
  },
});

export function ResourcePeriodFields({
  value,
  onChange,
}: {
  value: ResourcePeriod;
  onChange: (next: ResourcePeriod) => void;
}) {
  return (
    <div className="grid grid-cols-2 gap-3">
      <div className="space-y-2">
        <Label htmlFor="resource-start">Start date</Label>
        <Input
          id="resource-start"
          type="date"
          required
          value={value.start}
          onChange={(e) => onChange({ ...value, start: e.target.value })}
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor="resource-end">End date</Label>
        <Input
          id="resource-end"
          type="date"
          required
          min={value.start}
          value={value.end}
          onChange={(e) => onChange({ ...value, end: e.target.value })}
        />
      </div>
    </div>
  );
}

// Fields of one allocation; an unset cluster falls back to the first one listed.
export function AllocationFields({
  value,
  onChange,
}: {
  value: AllocationDraft;
  onChange: (next: AllocationDraft) => void;
}) {
  const clusters = useClusters().data ?? [];
  const first = clusters[0]?.id;
  React.useEffect(() => {
    if (!value.clusterId && first) onChange({ ...value, clusterId: first });
  }, [value, first, onChange]);
  const set = (patch: Partial<AllocationDraft>) => onChange({ ...value, ...patch });
  return (
    <>
      <div className="space-y-2">
        <Label htmlFor="allocation-name">Name</Label>
        <Input
          id="allocation-name"
          value={value.name}
          onChange={(e) => set({ name: e.target.value })}
        />
      </div>
      <div className="space-y-2">
        <Label htmlFor="allocation-cluster">Cluster</Label>
        <select
          id="allocation-cluster"
          value={value.clusterId}
          onChange={(e) => set({ clusterId: e.target.value, resourceIds: [], sus: {} })}
          className="h-9 w-full rounded-md border bg-background px-3 text-sm"
        >
          {clusters.map((c) => (
            <option key={c.id} value={c.id}>
              {c.name}
            </option>
          ))}
        </select>
      </div>
      <div className="space-y-2">
        <Label>Resources</Label>
        <ResourcePicker
          clusterId={value.clusterId}
          value={value.resourceIds}
          onChange={(resourceIds) => set({ resourceIds })}
          sus={value.sus}
          onSusChange={(sus) => set({ sus })}
        />
      </div>
      {value.resourceIds.length ? <ResourcePeriodFields value={value} onChange={set} /> : null}
    </>
  );
}
