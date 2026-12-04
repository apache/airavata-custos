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

import {
  LIMIT_COLUMNS,
  type LimitColumn,
  ResourceLimitsEditor,
  fromCount,
  resourceLimitsPayload,
  toCount,
} from "@/features/core/clusters/components/ResourceLimitsEditor";
import type { QoS, ResourceLimit } from "@/generated/slurm/zod.gen";
import { Button } from "@/shared/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/shared/ui/dialog";
import { Input } from "@/shared/ui/input";
import { Label } from "@/shared/ui/label";
import * as React from "react";
import { toast } from "sonner";
import { useCreateClusterQoS, useUpdateClusterQoS } from "../queries";

// Only a QoS takes a per-user limit.
export const QOS_LIMIT_COLUMNS: Array<LimitColumn<ResourceLimit>> = [
  ...LIMIT_COLUMNS,
  { field: "max_per_user", label: "Per user" },
];

type QoSDialogProps = {
  clusterId: string;
  qos: QoS | "new" | null;
  onOpenChange: (open: boolean) => void;
};

export function QoSDialog({ clusterId, qos, onOpenChange }: QoSDialogProps) {
  const existing = qos === "new" ? null : qos;
  return (
    <Dialog open={qos !== null} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>{existing ? `Edit QoS ${existing.name}` : "Add QoS"}</DialogTitle>
          <DialogDescription>QoS names are unique across all clusters.</DialogDescription>
        </DialogHeader>
        {qos !== null ? (
          <QoSForm
            key={existing?.id ?? "new"}
            clusterId={clusterId}
            qos={existing}
            onDone={() => onOpenChange(false)}
          />
        ) : null}
      </DialogContent>
    </Dialog>
  );
}

function QoSForm({
  clusterId,
  qos,
  onDone,
}: {
  clusterId: string;
  qos: QoS | null;
  onDone: () => void;
}) {
  const create = useCreateClusterQoS(clusterId);
  const update = useUpdateClusterQoS(clusterId);
  const save = qos ? update : create;
  const [name, setName] = React.useState(qos?.name ?? "");
  const [priority, setPriority] = React.useState(String(qos?.priority ?? 0));
  const [description, setDescription] = React.useState(qos?.description ?? "");
  const [maxWall, setMaxWall] = React.useState(fromCount(qos?.max_wall_minutes_per_job));
  const [maxJobs, setMaxJobs] = React.useState(fromCount(qos?.max_jobs_per_user));
  const [limits, setLimits] = React.useState<ResourceLimit[]>(qos?.resource_limits ?? []);

  return (
    <form
      className="space-y-4"
      onSubmit={(e) => {
        e.preventDefault();
        const payload = {
          name: name.trim(),
          description: description.trim(),
          priority: Number(priority || 0),
          max_wall_minutes_per_job: toCount(maxWall) ?? undefined,
          max_jobs_per_user: toCount(maxJobs) ?? undefined,
          resource_limits: resourceLimitsPayload(limits, QOS_LIMIT_COLUMNS),
        };
        const onSuccess = (saved: { name: string }) => {
          toast.success(`QoS ${saved.name} ${qos ? "saved" : "added"}.`);
          onDone();
        };
        if (!qos) return create.mutate(payload, { onSuccess });
        update.mutate({ id: qos.id, qos: payload }, { onSuccess });
      }}
    >
      <div className="grid grid-cols-2 gap-3">
        <div className="space-y-2">
          <Label htmlFor="qos-name">Name</Label>
          <Input
            id="qos-name"
            value={name}
            readOnly={Boolean(qos)}
            onChange={(e) => setName(e.target.value)}
            placeholder="long"
          />
        </div>
        <div className="space-y-2">
          <Label htmlFor="qos-priority">Priority</Label>
          <Input
            id="qos-priority"
            type="number"
            min={0}
            value={priority}
            onChange={(e) => setPriority(e.target.value)}
          />
        </div>
      </div>
      <div className="space-y-2">
        <Label htmlFor="qos-description">Description</Label>
        <Input
          id="qos-description"
          value={description}
          onChange={(e) => setDescription(e.target.value)}
        />
      </div>
      <div className="grid grid-cols-2 gap-3">
        <div className="space-y-2">
          <Label htmlFor="qos-max-wall">Wall minutes per job</Label>
          <Input
            id="qos-max-wall"
            type="number"
            min={0}
            value={maxWall}
            onChange={(e) => setMaxWall(e.target.value)}
          />
        </div>
        <div className="space-y-2">
          <Label htmlFor="qos-max-jobs">Jobs per user</Label>
          <Input
            id="qos-max-jobs"
            type="number"
            min={0}
            value={maxJobs}
            onChange={(e) => setMaxJobs(e.target.value)}
          />
        </div>
      </div>

      <fieldset className="space-y-2">
        <legend className="text-sm font-medium">Resource limits</legend>
        <ResourceLimitsEditor limits={limits} onChange={setLimits} columns={QOS_LIMIT_COLUMNS} />
      </fieldset>

      {qos ? (
        <p className="text-sm text-muted-foreground">Used by {qos.allocation_count} allocations</p>
      ) : null}
      {save.error ? <p className="text-destructive text-sm">{save.error.message}</p> : null}
      <DialogFooter>
        <Button type="button" variant="outline" onClick={onDone}>
          Cancel
        </Button>
        <Button type="submit" disabled={save.isPending || !name.trim()}>
          {save.isPending ? "Saving…" : qos ? "Save" : "Add QoS"}
        </Button>
      </DialogFooter>
    </form>
  );
}
