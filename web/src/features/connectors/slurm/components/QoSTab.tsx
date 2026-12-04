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

import { resourceLimitsSummary } from "@/features/core/clusters/components/ResourceLimitsEditor";
import type { QoS } from "@/generated/slurm/zod.gen";
import { requires, usePermissions } from "@/shared/casl/permissions";
import { ApiError } from "@/shared/api/client";
import { ConfirmDialog } from "@/shared/ui/ConfirmDialog";
import { DataTable, type DataTableColumn } from "@/shared/ui/DataTable";
import { ErrorState } from "@/shared/ui/ErrorState";
import { GuardedButton } from "@/shared/ui/GuardedButton";
import { CardSkeleton } from "@/shared/ui/Loading";
import { Input } from "@/shared/ui/input";
import * as React from "react";
import { useClusterQoS, useDeleteClusterQoS } from "../queries";
import { QOS_LIMIT_COLUMNS, QoSDialog } from "./QoSDialog";

// E.g. "Limit: cpu=64; Per user: gres/gpu=2; Jobs per user: 4".
function qosLimitsSummary(qos: QoS): string {
  const parts = [resourceLimitsSummary(qos.resource_limits, QOS_LIMIT_COLUMNS)];
  if (qos.max_jobs_per_user != null) parts.push(`Jobs per user: ${qos.max_jobs_per_user}`);
  return parts.filter(Boolean).join("; ") || "—";
}

// Renders nothing where the SLURM connector is not loaded.
export function QoSTab({ clusterId }: { clusterId: string | undefined }) {
  const can = usePermissions();
  const query = useClusterQoS(clusterId);
  const remove = useDeleteClusterQoS(clusterId ?? "");
  const [search, setSearch] = React.useState("");
  const [editing, setEditing] = React.useState<QoS | "new" | null>(null);
  const [deleting, setDeleting] = React.useState<QoS | null>(null);

  const rows = query.data ?? [];
  const needle = search.trim().toLowerCase();
  const filtered = rows.filter((row) =>
    `${row.name} ${row.description}`.toLowerCase().includes(needle),
  );

  const columns: Array<DataTableColumn<QoS>> = [
    {
      key: "name",
      header: "QoS",
      cell: (row) => (
        <div>
          <div className="font-medium text-foreground">{row.name}</div>
          {row.description ? (
            <div className="text-xs text-muted-foreground">{row.description}</div>
          ) : null}
        </div>
      ),
    },
    {
      key: "priority",
      header: "Priority",
      align: "right",
      cell: (row) => <span className="text-sm tabular-nums">{row.priority}</span>,
    },
    {
      key: "max_wall",
      header: "Wall minutes per job",
      align: "right",
      cell: (row) => (
        <span className="text-sm tabular-nums">{row.max_wall_minutes_per_job ?? "—"}</span>
      ),
    },
    {
      key: "limits",
      header: "Limits",
      cell: (row) => <span className="font-mono text-xs">{qosLimitsSummary(row)}</span>,
    },
    {
      key: "allocation_count",
      header: "Allocations",
      align: "right",
      cell: (row) => <span className="text-sm tabular-nums">{row.allocation_count}</span>,
    },
    {
      key: "actions",
      header: "",
      align: "right",
      interactive: true,
      cell: (row) => (
        <div className="flex justify-end gap-2">
          <GuardedButton
            variant="outline"
            size="sm"
            allowed={can.clustersWrite}
            reason={requires("clustersWrite")}
            onClick={() => setEditing(row)}
          >
            Edit
          </GuardedButton>
          <GuardedButton
            variant="destructive"
            size="sm"
            allowed={can.clustersWrite}
            reason={requires("clustersWrite")}
            onClick={() => {
              remove.reset();
              setDeleting(row);
            }}
          >
            Delete
          </GuardedButton>
        </div>
      ),
    },
  ];

  if (query.isLoading) return <CardSkeleton />;
  if (query.error instanceof ApiError && query.error.status === 404) return null;
  if (!query.data) {
    return <ErrorState message={query.error?.message ?? ""} onRetry={() => query.refetch()} />;
  }
  return (
    <div className="space-y-4">
      <h2 className="font-display text-base font-semibold text-foreground">QoS</h2>
      <div className="flex flex-col gap-3 sm:flex-row sm:items-center">
        <Input
          type="search"
          placeholder="Search QoS"
          value={search}
          onChange={(e) => setSearch(e.target.value)}
          aria-label="Search QoS"
          className="sm:w-72"
        />
        <GuardedButton
          allowed={can.clustersWrite && Boolean(clusterId)}
          reason={requires("clustersWrite")}
          onClick={() => setEditing("new")}
        >
          + Add QoS
        </GuardedButton>
      </div>

      <DataTable
        columns={columns}
        rows={filtered}
        rowKey={(row) => row.id}
        empty={rows.length === 0 ? "No QoS defined." : "No QoS match this search."}
      />

      {clusterId ? (
        <QoSDialog
          clusterId={clusterId}
          qos={editing}
          onOpenChange={(open) => {
            if (!open) setEditing(null);
          }}
        />
      ) : null}
      <ConfirmDialog
        open={deleting !== null}
        onOpenChange={(open) => {
          if (!open) setDeleting(null);
        }}
        title={`Delete QoS ${deleting?.name ?? ""}?`}
        confirmLabel="Delete"
        pending={remove.isPending}
        error={remove.error}
        onConfirm={() => {
          if (deleting) remove.mutate(deleting.id, { onSuccess: () => setDeleting(null) });
        }}
      >
        SLURM deletes it too. A QoS an allocation or member grants cannot be deleted.
      </ConfirmDialog>
    </div>
  );
}
