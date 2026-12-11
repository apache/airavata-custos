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
import { useAllocationMembers } from "@/features/core/allocations/queries";
import { usePermissions } from "@/shared/casl/permissions";
import { LimitsEditor } from "./LimitsEditor";
import { QoSGrantEditor } from "./QoSGrantEditor";

// AllocationSlurmTab edits an allocation's SLURM limits and QoS, and the limits of one member at a time.
export function AllocationSlurmTab({ allocationId }: { allocationId: string }) {
  const can = usePermissions();
  const members = useAllocationMembers(allocationId).data ?? [];
  const [memberId, setMemberId] = React.useState<string>();
  return (
    <div className="space-y-6">
      <section className="space-y-2">
        <h2 className="font-semibold">Allocation</h2>
        <QoSGrantEditor allocationId={allocationId} canEdit={can.allocationsWrite} />
        <LimitsEditor owner="allocations" id={allocationId} canEdit={can.allocationsWrite} />
      </section>
      <section className="space-y-2">
        <h2 className="font-semibold">Member</h2>
        <select
          aria-label="Member"
          value={memberId ?? ""}
          onChange={(e) => setMemberId(e.target.value || undefined)}
          className="h-9 w-80 rounded-md border bg-background px-3 text-sm"
        >
          <option value="">Choose a member</option>
          {members.map((m) => (
            <option key={m.id} value={m.id}>
              {m.display_name ?? m.email ?? m.user_id}
            </option>
          ))}
        </select>
        {memberId ? (
          <LimitsEditor
            key={memberId}
            owner="memberships"
            id={memberId}
            canEdit={can.allocationsWrite}
          />
        ) : null}
      </section>
    </div>
  );
}
