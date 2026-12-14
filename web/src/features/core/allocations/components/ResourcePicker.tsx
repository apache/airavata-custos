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

import { EffectiveRateCell } from "@/features/core/resources/components/ResourcesTab";
import { useResourceSummaries } from "@/features/core/resources/queries";
import { Input } from "@/shared/ui/input";

// SUs typed per resource ID for the resources being attached.
export type ResourceSUs = Record<string, string>;

// Each checked resource not in kept takes its SUs in sus.
export function ResourcePicker({
  clusterId,
  value,
  onChange,
  sus,
  onSusChange,
  kept = [],
}: {
  clusterId: string;
  value: string[];
  onChange: (next: string[]) => void;
  sus: ResourceSUs;
  onSusChange: (next: ResourceSUs) => void;
  kept?: string[];
}) {
  const resources = (useResourceSummaries().data ?? []).filter(
    (r) => r.compute_cluster_id === clusterId,
  );
  if (resources.length === 0) {
    return <p className="text-sm text-muted-foreground">No resources on this cluster.</p>;
  }
  return (
    <ul className="divide-y rounded-md border">
      {resources.map((r) => (
        <li key={r.id}>
          <label className="flex items-center gap-3 px-3 py-2">
            <input
              type="checkbox"
              checked={value.includes(r.id)}
              onChange={(e) =>
                onChange(e.target.checked ? [...value, r.id] : value.filter((id) => id !== r.id))
              }
            />
            <span className="flex-1 text-sm font-medium">{r.name}</span>
            {value.includes(r.id) && !kept.includes(r.id) ? (
              <Input
                aria-label={`${r.name} SUs`}
                type="number"
                min={0}
                step={1}
                placeholder="SUs"
                className="h-8 w-28"
                value={sus[r.id] ?? ""}
                onChange={(e) => onSusChange({ ...sus, [r.id]: e.target.value })}
              />
            ) : null}
            <EffectiveRateCell resource={r} />
          </label>
        </li>
      ))}
    </ul>
  );
}
