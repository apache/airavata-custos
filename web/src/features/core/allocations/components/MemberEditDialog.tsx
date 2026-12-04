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
  ResourceLimitsEditor,
  resourceLimitsPayload,
} from "@/features/core/clusters/components/ResourceLimitsEditor";
import { Button } from "@/shared/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/shared/ui/dialog";
import type { ResourceLimit, ResourceLimitInput } from "@/generated/core/zod.gen";
import { Label } from "@/shared/ui/label";
import * as React from "react";
import type { AllocationMembership } from "../schemas";

// Only these roles are portal-assignable. PI and CO_PI come from upstream and
// are never granted or revoked here. Status and end date are system-tracked.
const ROLES = ["ALLOCATION_MANAGER", "MEMBER"] as const;
type MemberRole = (typeof ROLES)[number];

const ROLE_LABELS: Record<MemberRole, string> = {
  ALLOCATION_MANAGER: "Allocation Manager",
  MEMBER: "Member",
};

export type MemberEditPayload = {
  role: MemberRole;
  // The allocation's limit applies on each resource left out.
  resourceLimits: ResourceLimitInput[];
};

export type MemberEditDialogProps = {
  member: AllocationMembership | null;
  onClose: () => void;
  onSubmit: (payload: MemberEditPayload) => void;
  isPending: boolean;
  canEditRole: boolean;
  // The Resource limits section shows only when set.
  canEditResourceLimits: boolean;
};

export function MemberEditDialog({
  member,
  onClose,
  onSubmit,
  isPending,
  canEditRole,
  canEditResourceLimits,
}: MemberEditDialogProps) {
  const [role, setRole] = React.useState<MemberRole>("MEMBER");
  const [limits, setLimits] = React.useState<ResourceLimit[]>([]);

  React.useEffect(() => {
    if (member) {
      setRole(member.role === "ALLOCATION_MANAGER" ? "ALLOCATION_MANAGER" : "MEMBER");
      setLimits(member.resource_limits ?? []);
    }
  }, [member]);

  return (
    <Dialog open={Boolean(member)} onOpenChange={(open) => !open && onClose()}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Edit member</DialogTitle>
          <DialogDescription>{member?.display_name ?? member?.user_id}</DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            onSubmit({ role, resourceLimits: resourceLimitsPayload(limits) });
          }}
        >
          <div className="space-y-2">
            <Label htmlFor="member-role">Role</Label>
            <select
              id="member-role"
              value={role}
              disabled={!canEditRole}
              onChange={(e) => setRole(ROLES.find((r) => r === e.target.value) ?? role)}
              className="h-9 w-full rounded-md border bg-background px-3 text-sm"
            >
              {ROLES.map((r) => (
                <option key={r} value={r}>
                  {ROLE_LABELS[r]}
                </option>
              ))}
            </select>
          </div>
          {canEditResourceLimits ? (
            <fieldset className="space-y-2">
              <legend className="text-sm font-medium">Resource limits</legend>
              <ResourceLimitsEditor limits={limits} onChange={setLimits} />
            </fieldset>
          ) : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={onClose}>
              Cancel
            </Button>
            <Button type="submit" disabled={isPending}>
              {isPending ? "Saving…" : "Save"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
