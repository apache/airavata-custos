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

import * as React from "react";
import { toast } from "sonner";
import { Button } from "@/shared/ui/button";
import { ErrorState } from "@/shared/ui/ErrorState";
import { Input } from "@/shared/ui/input";
import { CardSkeleton } from "@/shared/ui/Loading";
import type { ResourceLimit, SlurmOwner } from "../api";
import { useLimits, useSetLimits } from "../queries";

// LimitsEditor loads and saves the GrpTRES limits of an allocation or a membership. SU caps come from core.
export function LimitsEditor({
  owner,
  id,
  canEdit,
}: {
  owner: SlurmOwner;
  id: string;
  canEdit: boolean;
}) {
  const query = useLimits(owner, id);
  const save = useSetLimits(owner, id);
  const [rows, setRows] = React.useState<ResourceLimit[]>();
  if (query.isLoading) return <CardSkeleton />;
  if (query.error)
    return <ErrorState message={query.error.message} onRetry={() => query.refetch()} />;
  const shown = rows ?? query.data ?? [];
  const update = (i: number, row: ResourceLimit) =>
    setRows(shown.map((r, j) => (j === i ? row : r)));
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate(shown, {
          onSuccess: () => {
            setRows(undefined);
            toast.success("Limits saved.");
          },
          onError: (err) => toast.error(err.message),
        });
      }}
    >
      <table className="w-full text-sm">
        <thead className="text-left text-muted-foreground">
          <tr>
            <th className="font-normal">TRES</th>
            <th className="font-normal">GrpTRES</th>
            <th />
          </tr>
        </thead>
        <tbody>
          {shown.map((row, i) => (
            <tr key={i}>
              <td className="pr-2 py-1">
                <Input
                  aria-label="TRES"
                  placeholder="cpu, mem, gres/gpu"
                  value={row.tres}
                  disabled={!canEdit}
                  onChange={(e) => update(i, { ...row, tres: e.target.value })}
                />
              </td>
              <td className="pr-2 py-1">
                <Input
                  aria-label="GrpTRES"
                  type="number"
                  min={0}
                  value={row.grp_tres ?? ""}
                  disabled={!canEdit}
                  onChange={(e) =>
                    update(i, {
                      ...row,
                      grp_tres: e.target.value === "" ? null : Number(e.target.value),
                    })
                  }
                />
              </td>
              <td>
                <Button
                  variant="ghost"
                  size="sm"
                  disabled={!canEdit}
                  onClick={() => setRows(shown.filter((_, j) => j !== i))}
                >
                  Remove
                </Button>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
      <Button
        variant="outline"
        size="sm"
        disabled={!canEdit}
        onClick={() => setRows([...shown, { tres: "", grp_tres: null }])}
      >
        Add TRES
      </Button>
      {canEdit ? (
        <Button type="submit" size="sm" disabled={save.isPending || rows === undefined}>
          Save limits
        </Button>
      ) : null}
    </form>
  );
}
