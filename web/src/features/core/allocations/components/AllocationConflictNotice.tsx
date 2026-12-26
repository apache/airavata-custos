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

import Link from "next/link";
import type { ComputeAllocation } from "@/generated/core/zod.gen";
import { formatDay } from "@/lib/format";
import { requires, usePermissions } from "@/shared/casl/permissions";
import { GuardedButton } from "@/shared/ui/GuardedButton";
import { useAllocation, useResolveAllocationConflict } from "../queries";

// Asks an admin which of two conflicting allocations to keep; only one can be active on a cluster.
export function AllocationConflictNotice({ allocation }: { allocation: ComputeAllocation }) {
  const can = usePermissions();
  const other = useAllocation(allocation.conflicts_with).data;
  const resolve = useResolveAllocationConflict(allocation.id);
  if (!other) return null;
  const [earlier, later] =
    Date.parse(other.start_time) <= Date.parse(allocation.start_time)
      ? [other, allocation]
      : [allocation, other];
  const choices = [
    [
      earlier.id,
      "Keep the earlier one",
      `The later one starts after ${formatDay(earlier.end_time)}.`,
    ],
    [
      later.id,
      "Keep the later one",
      other.status === "INACTIVE"
        ? "The earlier one, turned off already, ends now."
        : `The earlier one ends the day before ${formatDay(later.start_time)}, or yesterday if that has passed.`,
    ],
  ] as const;
  return (
    <section
      aria-label="Allocation conflict"
      className="space-y-3 rounded-md border border-[color:var(--tone-warn-fg)]/30 bg-[color:var(--tone-warn-bg)] p-4 text-sm"
    >
      <p>
        Waiting for a decision. It conflicts with{" "}
        <Link href={`/projects/${other.project_id}/${other.id}`} className="font-medium underline">
          {other.name} ({formatDay(other.start_time)} to {formatDay(other.end_time)})
        </Link>
        , which {other.status === "INACTIVE" ? "was turned off before it ended" : "overlaps it"}.
      </p>
      <ul className="space-y-2">
        {choices.map(([id, label, result]) => (
          <li key={id} className="flex flex-wrap items-center gap-3">
            <GuardedButton
              variant="outline"
              className="w-44 shrink-0"
              allowed={can.allocationsWrite}
              reason={requires("allocationsWrite")}
              disabled={resolve.isPending}
              onClick={() => resolve.mutate(id)}
            >
              {label}
            </GuardedButton>
            <span>{result}</span>
          </li>
        ))}
      </ul>
      {resolve.error ? <p className="text-destructive">{resolve.error.message}</p> : null}
    </section>
  );
}
