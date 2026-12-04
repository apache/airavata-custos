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

import type { ResourceLimit } from "@/generated/core/zod.gen";
import { requires, usePermissions } from "@/shared/casl/permissions";
import { GuardedButton } from "@/shared/ui/GuardedButton";
import { Button } from "@/shared/ui/button";
import * as React from "react";
import { toast } from "sonner";
import { useCluster, useSetClusterResourceLimits } from "../queries";
import {
  ResourceLimitsEditor,
  resourceLimitsPayload,
  resourceLimitsSummary,
} from "./ResourceLimitsEditor";

// The limits on the cluster's root account, which bind every allocation on it.
export function ClusterResourceLimits({ clusterId }: { clusterId: string }) {
  const can = usePermissions();
  const cluster = useCluster(clusterId).data;
  const save = useSetClusterResourceLimits(clusterId);
  const [editing, setEditing] = React.useState<ResourceLimit[] | null>(null);

  return (
    <section className="space-y-3 rounded-lg border border-border p-4 text-sm">
      <div className="flex items-center justify-between">
        <h2 className="font-display text-base font-semibold text-foreground">Cluster limits</h2>
        {editing ? null : (
          <GuardedButton
            variant="outline"
            size="sm"
            allowed={can.clustersWrite && Boolean(cluster)}
            reason={requires("clustersWrite")}
            onClick={() => setEditing(cluster?.resource_limits ?? [])}
          >
            Edit
          </GuardedButton>
        )}
      </div>
      {editing ? (
        <form
          className="space-y-3"
          onSubmit={(e) => {
            e.preventDefault();
            save.mutate(resourceLimitsPayload(editing), {
              onSuccess: () => {
                toast.success("Cluster limits saved.");
                setEditing(null);
              },
            });
          }}
        >
          <ResourceLimitsEditor limits={editing} onChange={setEditing} />
          {save.error ? <p className="text-destructive text-sm">{save.error.message}</p> : null}
          <div className="flex justify-end gap-2">
            <Button type="button" variant="outline" onClick={() => setEditing(null)}>
              Cancel
            </Button>
            <Button type="submit" disabled={save.isPending}>
              {save.isPending ? "Saving…" : "Save"}
            </Button>
          </div>
        </form>
      ) : (
        <p className="font-mono text-xs">
          {resourceLimitsSummary(cluster?.resource_limits) || "none"}
        </p>
      )}
    </section>
  );
}
