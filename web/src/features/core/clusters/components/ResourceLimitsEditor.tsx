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

import type { ResourceLimit, ResourceLimitInput } from "@/generated/core/zod.gen";
import { Button } from "@/shared/ui/button";
import { Input } from "@/shared/ui/input";

type LimitRow = { resource_type: string };
type Count = number | null | undefined;
type LimitPayload<L> = { resource_type: string } & {
  [K in Exclude<keyof L, "resource_type">]?: number;
};

export type LimitColumn<L> = { field: Exclude<keyof L & string, "resource_type">; label: string };

export const LIMIT_COLUMNS: Array<LimitColumn<ResourceLimit>> = [
  { field: "limit", label: "Limit" },
  { field: "max_minutes", label: "Minutes" },
  { field: "max_per_job", label: "Per job" },
];

// The set limits by column, e.g. "Limit: cpu=64, gres/gpu=2; Per job: cpu=8".
export function resourceLimitsSummary<L extends LimitRow = ResourceLimit>(
  limits: L[] | null | undefined,
  columns = LIMIT_COLUMNS as unknown as Array<LimitColumn<L>>,
): string {
  const parts: string[] = [];
  for (const { field, label } of columns) {
    const set = (limits ?? []).filter((l) => l[field] != null);
    if (set.length)
      parts.push(`${label}: ${set.map((l) => `${l.resource_type}=${l[field]}`).join(", ")}`);
  }
  return parts.join("; ");
}

// The request body: rows without a resource type dropped, unset limits left out.
export function resourceLimitsPayload<L extends LimitRow = ResourceLimit>(
  limits: L[] | null | undefined,
  columns = LIMIT_COLUMNS as unknown as Array<LimitColumn<L>>,
): Array<LimitPayload<L>> {
  return (limits ?? [])
    .filter((l) => l.resource_type.trim() !== "")
    .map((l) => ({
      resource_type: l.resource_type.trim(),
      ...Object.fromEntries(columns.map((c) => [c.field, (l[c.field] as Count) ?? undefined])),
    })) as Array<LimitPayload<L>>;
}

export const resourceLimitsChanged = (
  sent: ResourceLimitInput[],
  saved: ResourceLimit[] | null | undefined,
) => JSON.stringify(sent) !== JSON.stringify(resourceLimitsPayload(saved));

// An empty field clears the limit.
export const toCount = (text: string) => (text.trim() === "" ? null : Number(text));
export const fromCount = (n: Count) => (n == null ? "" : String(n));

type ResourceLimitsEditorProps<L extends LimitRow> = {
  limits: L[];
  onChange: (limits: L[]) => void;
  columns?: Array<LimitColumn<L>>;
};

export function ResourceLimitsEditor<L extends LimitRow = ResourceLimit>({
  limits,
  onChange,
  columns = LIMIT_COLUMNS as unknown as Array<LimitColumn<L>>,
}: ResourceLimitsEditorProps<L>) {
  const setLimit = (i: number, patch: Partial<L>) =>
    onChange(limits.map((row, j) => (j === i ? { ...row, ...patch } : row)));
  const unset = Object.fromEntries(columns.map((c) => [c.field, null]));
  return (
    <div className="space-y-2">
      {limits.length > 0 ? (
        <table className="w-full text-sm">
          <thead>
            <tr className="text-left text-xs text-muted-foreground">
              <th className="pb-1 font-normal">Resource</th>
              {columns.map((c) => (
                <th key={c.field} className="pb-1 font-normal">
                  {c.label}
                </th>
              ))}
              <th />
            </tr>
          </thead>
          <tbody>
            {limits.map((limit, i) => (
              <tr key={i}>
                <td className="pr-2 pb-1">
                  <Input
                    aria-label={`Resource ${i + 1}`}
                    value={limit.resource_type}
                    placeholder="gres/gpu"
                    onChange={(e) => setLimit(i, { resource_type: e.target.value } as Partial<L>)}
                  />
                </td>
                {columns.map((c) => (
                  <td key={c.field} className="pr-2 pb-1">
                    <Input
                      aria-label={`${c.label} ${limit.resource_type || i + 1}`}
                      type="number"
                      min={0}
                      value={fromCount(limit[c.field] as Count)}
                      onChange={(e) =>
                        setLimit(i, { [c.field]: toCount(e.target.value) } as Partial<L>)
                      }
                    />
                  </td>
                ))}
                <td className="pb-1">
                  <Button
                    type="button"
                    variant="ghost"
                    size="sm"
                    aria-label={`Remove ${limit.resource_type || "resource"} limit`}
                    onClick={() => onChange(limits.filter((_, j) => j !== i))}
                  >
                    ×
                  </Button>
                </td>
              </tr>
            ))}
          </tbody>
        </table>
      ) : null}
      <Button
        type="button"
        variant="link"
        className="h-auto p-0"
        onClick={() => onChange([...limits, { resource_type: "", ...unset } as L])}
      >
        + Add limit
      </Button>
      <p className="text-xs text-muted-foreground">
        Limits count units of the resource: CPU cores, GPUs, MB of memory.
      </p>
    </div>
  );
}
