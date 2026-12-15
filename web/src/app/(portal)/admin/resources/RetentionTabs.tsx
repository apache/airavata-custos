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

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { CornerDownRight, HardDrive, Pencil, Server, User } from "lucide-react";
import Link from "next/link";
import * as React from "react";
import { toast } from "sonner";
import { type Storage, zGetStoragesResponse } from "@/generated/core/zod.gen";
import { DAY_MS } from "@/lib/time";
import { apiFetch } from "@/shared/api/client";
import { useAbility } from "@/shared/casl/AbilityProvider";
import { Button } from "@/shared/ui/button";
import { DataTable, type DataTableColumn, type DataTableProps } from "@/shared/ui/DataTable";
import { Dialog, DialogContent, DialogFooter, DialogHeader, DialogTitle } from "@/shared/ui/dialog";
import { ErrorState } from "@/shared/ui/ErrorState";
import { Input } from "@/shared/ui/input";
import { TableSkeleton } from "@/shared/ui/Loading";
import { Label } from "@/shared/ui/label";
import { UsageBar } from "@/shared/ui/UsageBar";

const GIB = 1024 ** 3;
const BYTE_UNITS = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
const MAX_QUOTA_DAYS = 90;

// Rows an admin may remove.
const DISPOSABLE_ROW_CLASS = "bg-[color:var(--tone-warn-bg)]/40";

type Folder = Storage & { inherited: boolean };

// Marks a folder without a quota inside a folder with one, whose quota it counts against.
const markInherited = (folders: Storage[]): Folder[] =>
  folders.map((folder) => ({
    ...folder,
    inherited:
      !folder.quota_bytes &&
      folders.some(
        (parent) =>
          parent.quota_bytes &&
          parent.compute_cluster_id === folder.compute_cluster_id &&
          folder.path.startsWith(`${parent.path}/`),
      ),
  }));

const formatDay = (iso: string) => new Date(iso).toLocaleDateString();

const monoText = (text: string) => <span className="font-mono text-xs">{text}</span>;

const inheritedNote = <span className="text-xs text-muted-foreground">Inherited</span>;

const formatBytes = (n: number) => {
  const unit = n > 0 ? Math.min(BYTE_UNITS.length - 1, Math.floor(Math.log2(n) / 10)) : 0;
  return `${(n / 1024 ** unit).toFixed(unit ? 1 : 0)} ${BYTE_UNITS[unit]}`;
};

// An admin's row button that deletes target's path, toasts the outcome and refreshes the list.
function useDeleteColumn<T>(
  listKey: string,
  variant: "destructive" | "outline",
  label: string,
  target: (row: T) => { path: string; done: string } | false,
): DataTableColumn<T> {
  const queryClient = useQueryClient();
  const canManage = useAbility().can("manage", "Cluster");
  const deletion = useMutation({
    mutationFn: ({ path }: { path: string; done: string }) => apiFetch(path, { method: "DELETE" }),
    onSuccess: (_, { done }) => {
      toast.success(done);
      return queryClient.invalidateQueries({ queryKey: [listKey] });
    },
    onError: (err) => toast.error(err.message),
  });
  return {
    key: "actions",
    header: "",
    width: "6rem",
    align: "right",
    interactive: true,
    cell: (row) => {
      const rowTarget = canManage && target(row);
      return rowTarget ? (
        <Button
          size="xs"
          variant={variant}
          disabled={deletion.isPending}
          onClick={() => deletion.mutate(rowTarget)}
        >
          {label}
        </Button>
      ) : null;
    },
  };
}

function Listing<T>({
  listKey,
  path,
  parse,
  keep = () => true,
  ...table
}: Omit<DataTableProps<T>, "rows"> & {
  listKey: string;
  path: string;
  parse: (data: unknown) => T[];
  keep?: (row: T) => boolean;
}) {
  const query = useQuery({
    queryKey: [listKey, path],
    queryFn: async () => parse(await apiFetch(path)),
  });
  if (query.isLoading) return <TableSkeleton rows={6} columns={table.columns.length} />;
  if (query.error)
    return <ErrorState message={query.error.message} onRetry={() => void query.refetch()} />;
  return <DataTable {...table} rows={(query.data ?? []).filter(keep)} />;
}

// Sets a temporary hard limit on a folder's own quota; the change and its history are audited under cluster:path.
function QuotaDialog({ folder, onClose }: { folder: Folder; onClose: () => void }) {
  const queryClient = useQueryClient();
  const [gib, setGib] = React.useState(String(folder.quota_bytes / GIB));
  const [until, setUntil] = React.useState("");
  const [reason, setReason] = React.useState("");
  const latestUntil = new Date(Date.now() + MAX_QUOTA_DAYS * DAY_MS).toISOString().slice(0, 10);
  const save = useMutation({
    mutationFn: () =>
      apiFetch(`/storages/${folder.id}`, {
        method: "PUT",
        body: {
          quota_bytes: Math.round(Number(gib) * GIB),
          quota_until: new Date(`${until}T23:59:59`).toISOString(),
          reason,
        },
      }),
    onSuccess: () => {
      toast.success(`${folder.path} quota set until ${until}`);
      onClose();
      return queryClient.invalidateQueries({ queryKey: ["storages"] });
    },
    onError: (err) => toast.error(err.message),
  });
  return (
    <Dialog open onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Quota for {folder.path}</DialogTitle>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate();
          }}
        >
          <div className="space-y-2">
            <Label htmlFor="quota-gib">Hard limit (GiB)</Label>
            <Input
              id="quota-gib"
              type="number"
              min="1"
              step="any"
              value={gib}
              onChange={(e) => setGib(e.target.value)}
              required
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="quota-until">Until, then back to the configured limit</Label>
            <Input
              id="quota-until"
              type="date"
              max={latestUntil}
              value={until}
              onChange={(e) => setUntil(e.target.value)}
              required
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="quota-reason">Reason</Label>
            <Input id="quota-reason" value={reason} onChange={(e) => setReason(e.target.value)} />
          </div>
          <DialogFooter>
            <Link
              href={`/admin/traces?q=${encodeURIComponent(`${folder.compute_cluster_id}:${folder.path}`)}`}
              className="mr-auto self-center text-sm hover:underline"
            >
              History
            </Link>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending}>
              Save
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

// Folders a storage connector created. A deleted owner's folder stays here until an admin deletes it.
export function StorageFoldersTab({ clusterId }: { clusterId: string | undefined }) {
  const canManage = useAbility().can("manage", "Cluster");
  const [editing, setEditing] = React.useState<Folder | null>(null);
  const deleteColumn = useDeleteColumn<Folder>(
    "storages",
    "destructive",
    "Delete",
    (row) =>
      row.status === "pending_deletion" && {
        path: `/storages/${row.id}`,
        done: `${row.path} deleted`,
      },
  );
  const columns: Array<DataTableColumn<Folder>> = [
    {
      key: "path",
      header: "Folder",
      cell: (row) => {
        const Icon = row.inherited ? CornerDownRight : HardDrive;
        return (
          <span
            className="flex items-center gap-2"
            title={row.status === "active" ? "Active" : "Owner deleted"}
          >
            <Icon
              aria-hidden
              className={`size-3.5 shrink-0 ${row.status === "active" ? "text-[color:var(--tone-ok-fg)]" : "text-muted-foreground/40"}`}
            />
            {monoText(row.path)}
          </span>
        );
      },
    },
    {
      key: "owner",
      header: "Owner",
      width: "16rem",
      interactive: true,
      cell: (row) => (
        <span
          className="flex items-center gap-3 whitespace-nowrap"
          title={`${row.owner}:${row.group}`.replace(/^0:/, "root:")}
        >
          {row.allocation_id ? (
            <Link
              href={`/allocations/${row.allocation_id}`}
              className="flex items-center gap-1 hover:underline"
            >
              <Server aria-hidden className="size-3.5 text-muted-foreground" />
              {row.allocation_name}
            </Link>
          ) : null}
          {row.username ? (
            <span className="flex items-center gap-1">
              <User aria-hidden className="size-3.5 text-muted-foreground" />
              {monoText(row.username)}
            </span>
          ) : null}
        </span>
      ),
    },
    {
      key: "validity",
      header: "Validity",
      width: "13rem",
      cell: (row) =>
        row.start_time && row.end_time ? (
          <span className="whitespace-nowrap">
            {formatDay(row.start_time)} – {formatDay(row.end_time)}
          </span>
        ) : (
          "—"
        ),
    },
    {
      key: "quota",
      header: "Quota",
      width: "7rem",
      interactive: true,
      cell: (row) =>
        row.quota_bytes ? (
          <span className="flex items-center gap-1 whitespace-nowrap">
            {formatBytes(row.quota_bytes)}
            {row.quota_until && new Date(row.quota_until) > new Date() ? (
              <span className="text-xs text-muted-foreground">
                until {formatDay(row.quota_until)}
              </span>
            ) : null}
            {canManage ? (
              <button type="button" aria-label="Edit quota" onClick={() => setEditing(row)}>
                <Pencil
                  aria-hidden
                  className="size-3 text-muted-foreground hover:text-foreground"
                />
              </button>
            ) : null}
          </span>
        ) : row.inherited ? (
          inheritedNote
        ) : (
          "—"
        ),
    },
    {
      key: "used",
      header: "Used",
      width: "12rem",
      cell: (row) =>
        row.quota_bytes && row.used_bytes !== undefined ? (
          <UsageBar
            size="sm"
            value={row.used_bytes}
            max={row.quota_bytes}
            label={formatBytes(row.used_bytes)}
            className="min-w-32"
          />
        ) : row.inherited ? (
          inheritedNote
        ) : null,
    },
    deleteColumn,
  ];
  return (
    <>
      <Listing
        listKey="storages"
        path="/storages"
        parse={(data) => markInherited(zGetStoragesResponse.parse(data))}
        columns={columns}
        rowKey={(row) => row.id}
        rowClassName={(row) => (row.status === "active" ? undefined : DISPOSABLE_ROW_CLASS)}
        keep={(row) => row.compute_cluster_id === clusterId}
        empty="No folders recorded."
      />
      {editing ? <QuotaDialog folder={editing} onClose={() => setEditing(null)} /> : null}
    </>
  );
}
