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
import { useClusterQoS, useQoSGrant, useSetQoSGrant } from "../queries";

// QoSGrantEditor picks the QoS an allocation is granted from those SLURM defines on its cluster. The first picked is
// the default QoS. Its members inherit them. Without the cluster, it shows the grant read-only.
export function QoSGrantEditor({
  allocationId,
  clusterId,
  canEdit,
}: {
  allocationId: string;
  clusterId: string | undefined;
  canEdit: boolean;
}) {
  const query = useQoSGrant(allocationId);
  const catalog = useClusterQoS(clusterId);
  const save = useSetQoSGrant(allocationId);
  const [picked, setPicked] = React.useState<string[]>();
  const error = query.error ?? catalog.error;
  if (error)
    return (
      <ErrorState
        message={error.message}
        onRetry={() => {
          query.refetch();
          if (clusterId) catalog.refetch();
        }}
      />
    );
  const shown = picked ?? query.data ?? [];
  if (!clusterId)
    return (
      <p className="text-sm">
        QoS: {shown.join(", ") || "Inherited"}
        <span className="text-muted-foreground"> (picking QoS needs core:clusters:read)</span>
      </p>
    );
  // A granted QoS SLURM no longer lists stays visible, so it can be removed.
  const names = [...new Set([...(catalog.data ?? []).map((q) => q.name), ...shown])];
  return (
    <form
      className="space-y-2"
      onSubmit={(e) => {
        e.preventDefault();
        save.mutate(shown, {
          onSuccess: () => {
            setPicked(undefined);
            toast.success("QoS saved.");
          },
          onError: (err) => toast.error(err.message),
        });
      }}
    >
      <fieldset className="flex flex-wrap gap-4 text-sm" aria-label="QoS">
        {names.length === 0 && !catalog.isLoading ? (
          <span className="text-muted-foreground">SLURM lists no QoS on this cluster.</span>
        ) : null}
        {names.map((name) => (
          <label
            key={name}
            className="flex items-center gap-1"
            title={catalog.data?.find((q) => q.name === name)?.description}
          >
            <input
              type="checkbox"
              checked={shown.includes(name)}
              disabled={!canEdit || query.isLoading}
              onChange={(e) =>
                setPicked(e.target.checked ? [...shown, name] : shown.filter((n) => n !== name))
              }
            />
            {name}
            {shown[0] === name ? <span className="text-muted-foreground">(default)</span> : null}
          </label>
        ))}
      </fieldset>
      {canEdit ? (
        <Button type="submit" size="sm" disabled={save.isPending || picked === undefined}>
          Save QoS
        </Button>
      ) : null}
    </form>
  );
}
