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

import type {
  ComputeAllocation,
  ComputeAllocationResourceMappingDiff,
} from "@/generated/core/zod.gen";
import { formatDateTime } from "@/lib/format";
import { DataTable, type DataTableColumn } from "@/shared/ui/DataTable";
import { ErrorState } from "@/shared/ui/ErrorState";
import { TableSkeleton } from "@/shared/ui/Loading";
import { useAllocationDiffs } from "../queries";

export type AllocationHistoryTabProps = {
  allocation: ComputeAllocation;
};

// Periods are UTC calendar days.
const day = (iso: string) => iso.slice(0, 10);

export function AllocationHistoryTab({ allocation }: AllocationHistoryTabProps) {
  const query = useAllocationDiffs(allocation.id);

  if (query.isLoading) return <TableSkeleton rows={3} columns={5} />;
  if (query.error) {
    return <ErrorState message={query.error.message} onRetry={() => query.refetch()} />;
  }
  const rows = [...(query.data ?? [])].sort(
    (a, b) => new Date(b.created_at).getTime() - new Date(a.created_at).getTime(),
  );

  const columns: Array<DataTableColumn<ComputeAllocationResourceMappingDiff>> = [
    {
      key: "when",
      header: "When",
      width: "12rem",
      cell: (row) => (
        <span className="text-sm text-muted-foreground">{formatDateTime(row.created_at)}</span>
      ),
    },
    {
      key: "type",
      header: "Type",
      width: "10rem",
      cell: (row) => <span className="text-sm">{row.diff_type}</span>,
    },
    {
      key: "su",
      header: "SU change",
      width: "10rem",
      align: "right",
      cell: (row) => (
        <span className="tabular-nums">
          {new Intl.NumberFormat(undefined, { signDisplay: "exceptZero" }).format(
            row.su_amount_delta,
          )}
        </span>
      ),
    },
    {
      key: "resource",
      header: "Resource",
      cell: (row) => <span className="text-sm">{row.compute_cluster_resource_id}</span>,
    },
    {
      key: "period",
      header: "Period",
      width: "14rem",
      cell: (row) => (
        <span className="text-sm text-muted-foreground">
          {day(row.start_time)} – {day(row.end_time)}
        </span>
      ),
    },
  ];

  return (
    <DataTable
      columns={columns}
      rows={rows}
      rowKey={(row) => row.id}
      empty="No history recorded for this allocation."
    />
  );
}
