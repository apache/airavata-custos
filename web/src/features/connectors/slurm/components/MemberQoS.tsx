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

import { useAllocation } from "@/features/core/allocations/queries";
import type { AllocationMembership } from "@/features/core/allocations/schemas";
import { requires, usePermissions } from "@/shared/casl/permissions";
import { SaveDialog } from "@/shared/ui/ConfirmDialog";
import type { DataTableColumn } from "@/shared/ui/DataTable";
import { GuardedButton } from "@/shared/ui/GuardedButton";
import * as React from "react";
import { useAllocationQoS, useClusterQoSNames, useSetMemberQoS } from "../queries";
import { QoSBadges } from "./QoSBadges";
import { QoSPicker } from "./QoSPicker";

export const memberQoSColumn: DataTableColumn<AllocationMembership> = {
  key: "qos",
  header: "QoS",
  interactive: true,
  cell: (member) => <MemberQoSCell member={member} />,
};

function MemberQoSCell({ member }: { member: AllocationMembership }) {
  const can = usePermissions();
  const grants = useAllocationQoS(member.compute_allocation_id).data;
  const [editing, setEditing] = React.useState(false);
  const own = grants?.members?.[member.id] ?? null;
  const name = member.display_name ?? member.user_id;
  return (
    <div className="flex flex-wrap items-center gap-1.5 text-sm">
      <QoSBadges qos={own} inherited="Inherits allocation" />
      <GuardedButton
        variant="link"
        size="sm"
        className="h-auto p-0"
        allowed={can.allocationsWrite}
        reason={requires("allocationsWrite")}
        aria-label={`Edit QoS of ${name}`}
        onClick={() => setEditing(true)}
      >
        Edit
      </GuardedButton>
      {editing ? (
        <MemberQoSDialog
          member={member}
          own={own}
          canInherit={!!grants?.qos?.length}
          onOpenChange={setEditing}
        />
      ) : null}
    </div>
  );
}

type MemberQoSDialogProps = {
  member: AllocationMembership;
  // The member's own QoS; null inherits the allocation's.
  own: string[] | null;
  // SLURM cannot drop a member's own QoS while the allocation has no QoS.
  canInherit: boolean;
  onOpenChange: (open: boolean) => void;
};

// Mounted only while open, so the fields start from the current QoS each time.
export function MemberQoSDialog({ member, own, canInherit, onOpenChange }: MemberQoSDialogProps) {
  const save = useSetMemberQoS();
  const canReadClusters = usePermissions().clustersRead;
  const clusterId = useAllocation(member.compute_allocation_id).data?.compute_cluster_id;
  const options = useClusterQoSNames(canReadClusters ? clusterId : undefined);
  const [setsOwn, setSetsOwn] = React.useState(own != null);
  const [qos, setQoS] = React.useState(own ?? []);
  return (
    <SaveDialog
      title="Member QoS"
      description={member.display_name ?? member.user_id}
      save={save}
      canSave={!setsOwn || qos.length > 0}
      onOpenChange={onOpenChange}
      onSave={() =>
        save.mutate(
          { membershipId: member.id, qos: setsOwn ? qos : [] },
          { onSuccess: () => onOpenChange(false) },
        )
      }
    >
      <div className="flex gap-4 text-sm">
        <label className="flex items-center gap-2">
          <input
            type="radio"
            name="member-qos-mode"
            checked={!setsOwn}
            disabled={!canInherit && own != null}
            onChange={() => setSetsOwn(false)}
          />
          Inherit allocation
        </label>
        <label className="flex items-center gap-2">
          <input
            type="radio"
            name="member-qos-mode"
            checked={setsOwn}
            onChange={() => setSetsOwn(true)}
          />
          Set for member
        </label>
      </div>
      {setsOwn ? <QoSPicker options={options} qos={qos} onChange={setQoS} /> : null}
    </SaveDialog>
  );
}
