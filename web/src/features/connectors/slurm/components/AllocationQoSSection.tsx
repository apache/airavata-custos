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

import type { ComputeAllocation } from "@/generated/core/zod.gen";
import { requires, usePermissions } from "@/shared/casl/permissions";
import { SaveDialog } from "@/shared/ui/ConfirmDialog";
import { GuardedButton } from "@/shared/ui/GuardedButton";
import * as React from "react";
import { toast } from "sonner";
import { useAllocationQoS, useClusterQoSNames, useSetAllocationQoS } from "../queries";
import { QoSBadges } from "./QoSBadges";
import { QoSPicker } from "./QoSPicker";

// The allocation's QoS, which members inherit unless they have their own.
export function AllocationQoSSection({ allocation }: { allocation: ComputeAllocation }) {
  const can = usePermissions();
  const granted = useAllocationQoS(allocation.id).data?.qos ?? [];
  const [editing, setEditing] = React.useState(false);
  return (
    <section className="space-y-3 rounded-lg border border-border p-4 text-sm">
      <div className="flex items-center justify-between">
        <h2 className="font-display text-base font-semibold text-foreground">QoS</h2>
        <GuardedButton
          variant="outline"
          size="sm"
          allowed={can.allocationsWrite}
          reason={requires("allocationsWrite")}
          onClick={() => setEditing(true)}
        >
          Edit
        </GuardedButton>
      </div>
      <div className="flex flex-wrap gap-1.5">
        <QoSBadges qos={granted} />
      </div>
      {editing ? (
        <AllocationQoSDialog allocation={allocation} granted={granted} onOpenChange={setEditing} />
      ) : null}
    </section>
  );
}

// Mounted only while open, so the picker starts from the current QoS each time.
function AllocationQoSDialog({
  allocation,
  granted,
  onOpenChange,
}: {
  allocation: ComputeAllocation;
  granted: string[];
  onOpenChange: (open: boolean) => void;
}) {
  const save = useSetAllocationQoS(allocation.id);
  const canReadClusters = usePermissions().clustersRead;
  const options = useClusterQoSNames(canReadClusters ? allocation.compute_cluster_id : undefined);
  const [qos, setQoS] = React.useState(granted);
  return (
    <SaveDialog
      title="QoS"
      description="Members inherit these QoS unless set for a member."
      save={save}
      onOpenChange={onOpenChange}
      onSave={() =>
        save.mutate(qos, {
          onSuccess: () => {
            toast.success("QoS saved.");
            onOpenChange(false);
          },
        })
      }
    >
      <QoSPicker options={options} qos={qos} onChange={setQoS} />
    </SaveDialog>
  );
}
