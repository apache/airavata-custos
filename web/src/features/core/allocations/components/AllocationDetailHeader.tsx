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
import { formatNumber } from "@/lib/format";
import { CopyValue } from "@/shared/ui/CopyValue";
import { MetaItem, MetaRow } from "@/shared/ui/MetaRow";
import { StatusBadge, statusBadgeVariantFromAllocationStatus } from "@/shared/ui/StatusBadge";
import { Gauge, Server, UserSquare } from "lucide-react";

export type AllocationDetailHeaderProps = {
  allocation: ComputeAllocation;
  memberCount: number;
};

export function AllocationDetailHeader({ allocation, memberCount }: AllocationDetailHeaderProps) {
  return (
    <header className="space-y-4">
      <div>
        <h1 className="font-display text-[28px] font-bold leading-tight text-foreground">
          {allocation.name}
        </h1>
        <p className="mt-1 font-mono text-xs text-muted-foreground">
          ID:{" "}
          <CopyValue
            value={allocation.id}
            label="allocation ID"
            className="text-muted-foreground"
          />
        </p>
      </div>
      <MetaItem
        className="hidden"
        icon={Server}
        label="Cluster"
        value={allocation.compute_cluster_id}
      />
      <div className="flex flex-wrap items-center gap-3">
        <StatusBadge
          variant={statusBadgeVariantFromAllocationStatus(allocation.status)}
          label={allocation.status}
          className="py-1.5"
        />
        <MetaRow>
          <MetaItem icon={Gauge} label="Initial SUs" value={formatNumber(allocation.su_amount)} />
          <MetaItem icon={UserSquare} label="Members" value={memberCount} />
        </MetaRow>
      </div>
    </header>
  );
}
