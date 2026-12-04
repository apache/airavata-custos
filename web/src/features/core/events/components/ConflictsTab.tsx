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

import { toast } from "sonner";
import { type ConflictDiff, type ConflictKind, zConflictKind } from "@/generated/core/zod.gen";
import { cn } from "@/lib/utils";
import { requires, usePermissions } from "@/shared/casl/permissions";
import { DataTable, type DataTableColumn } from "@/shared/ui/DataTable";
import { EmptyState } from "@/shared/ui/EmptyState";
import { ErrorState } from "@/shared/ui/ErrorState";
import { GuardedButton } from "@/shared/ui/GuardedButton";
import { CardSkeleton } from "@/shared/ui/Loading";
import { useConflictedDeliveries, useRetryDelivery } from "../queries";
import type { Delivery } from "../types";
import { relativeTime } from "../utils";

const KIND: Record<ConflictKind, { label: string; dot: string }> = {
  only_on_endpoint: { label: "Only on endpoint", dot: "bg-[color:var(--tone-info-fg)]" },
  missing_on_endpoint: { label: "Missing on endpoint", dot: "bg-[color:var(--tone-error-fg)]" },
  differs: { label: "Differs", dot: "bg-[color:var(--tone-warn-fg)]" },
};

function KindDot({ kind }: { kind: ConflictKind }) {
  return <span aria-hidden className={cn("size-2 shrink-0 rounded-full", KIND[kind].dot)} />;
}

const columns: Array<DataTableColumn<ConflictDiff>> = [
  {
    key: "property",
    header: "Property",
    cell: (d) => (
      <span className="inline-flex items-center gap-2" title={KIND[d.kind].label}>
        <KindDot kind={d.kind} />
        {d.property}
      </span>
    ),
  },
  {
    key: "custos",
    header: "Custos",
    cell: (d) => <span className="font-mono text-xs">{d.custos || "—"}</span>,
  },
  {
    key: "endpoint",
    header: "Endpoint",
    cell: (d) => <span className="font-mono text-xs">{d.endpoint || "—"}</span>,
  },
  {
    key: "note",
    header: "",
    cell: (d) =>
      d.ephemeral ? (
        <span className="text-xs text-muted-foreground">
          Ephemeral · set in the endpoint config, comes back on restart
        </span>
      ) : null,
  },
];

function ConflictCard({ delivery }: { delivery: Delivery }) {
  const can = usePermissions();
  const retry = useRetryDelivery();
  const diffs = delivery.conflict ?? [];
  const ephemeral = diffs.some((d) => d.ephemeral);

  const run = (override: boolean, done: string) =>
    retry.mutate(
      { id: delivery.id, override },
      {
        onSuccess: () => toast.success(done),
        onError: (err) => toast.error(err.message),
      },
    );

  return (
    <section className="space-y-3 rounded-lg border border-border bg-card p-4">
      <div className="flex flex-wrap items-start justify-between gap-3">
        <div className="space-y-1">
          <h3 className="font-medium">{delivery.event.event_type}</h3>
          <p className="text-xs text-muted-foreground">
            Started {relativeTime(delivery.event.created_at)} · {delivery.subscriber}
          </p>
        </div>
        <div className="flex gap-2">
          <GuardedButton
            variant="outline"
            size="sm"
            allowed={can.eventsManage}
            reason={requires("eventsManage")}
            disabled={retry.isPending}
            onClick={() => run(false, "Re-check started")}
          >
            Re-check endpoint
          </GuardedButton>
          <GuardedButton
            size="sm"
            allowed={can.eventsManage && !ephemeral}
            reason={
              can.eventsManage ? "An ephemeral diff cannot be overridden" : requires("eventsManage")
            }
            disabled={retry.isPending}
            onClick={() => run(true, "Override started")}
          >
            Allow override
          </GuardedButton>
        </div>
      </div>

      <p className="text-sm">
        {diffs.length} {diffs.length === 1 ? "diff" : "diffs"} unresolved. Fix the endpoint by hand
        and re-check, or allow Custos to write over it.
      </p>
      <DataTable columns={columns} rows={diffs} rowKey={(d) => d.property + d.custos} />
    </section>
  );
}

export function ConflictsTab() {
  const conflicts = useConflictedDeliveries();
  const rows = conflicts.data ?? [];

  return (
    <div className="space-y-4">
      <div className="flex flex-col gap-2 sm:flex-row sm:items-center sm:justify-between">
        <p className="text-sm text-muted-foreground">
          Workflows paused because an endpoint differs from Custos. A workflow resumes once all of
          its diffs are resolved.
        </p>
        <ul className="flex gap-4 text-xs text-muted-foreground" aria-label="Legend">
          {zConflictKind.options.map((kind) => (
            <li key={kind} className="inline-flex items-center gap-1.5">
              <KindDot kind={kind} />
              {KIND[kind].label}
            </li>
          ))}
        </ul>
      </div>
      {conflicts.isLoading ? (
        <CardSkeleton />
      ) : conflicts.error ? (
        <ErrorState message={conflicts.error.message} onRetry={() => conflicts.refetch()} />
      ) : rows.length === 0 ? (
        <EmptyState heading="No conflicts" description="Every workflow matches its endpoint." />
      ) : (
        rows.map((d) => <ConflictCard key={d.id} delivery={d} />)
      )}
    </div>
  );
}
