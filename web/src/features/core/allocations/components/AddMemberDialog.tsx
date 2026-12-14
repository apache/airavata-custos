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

import { ASSIGNABLE_PROJECT_ROLES, PROJECT_ROLE_LABELS } from "@/features/core/projects/schemas";
import { useUserEmailSearch } from "@/features/core/users/queries";
import { requires } from "@/shared/casl/permissions";
import { SuggestInput } from "@/shared/ui/SuggestInput";
import { Button } from "@/shared/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/shared/ui/dialog";
import { Label } from "@/shared/ui/label";
import * as React from "react";
import type { CreateMembershipPayload } from "../schemas";

export type Role = (typeof ASSIGNABLE_PROJECT_ROLES)[number];

export type AddMemberDialogProps = {
  open: boolean;
  onOpenChange: (open: boolean) => void;
  allocationId: string;
  defaultEndTime: string | null;
  onSubmit: (payload: CreateMembershipPayload, role: Role) => void;
  isPending: boolean;
  canSetRole: boolean;
};

export function AddMemberDialog({
  open,
  onOpenChange,
  allocationId,
  defaultEndTime,
  onSubmit,
  isPending,
  canSetRole,
}: AddMemberDialogProps) {
  const [email, setEmail] = React.useState("");
  const [role, setRole] = React.useState<Role>("MEMBER");
  const { suggestions, match, emptyMessage } = useUserEmailSearch(email, open);
  React.useEffect(() => {
    if (!open) {
      setEmail("");
      setRole("MEMBER");
    }
  }, [open]);

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Add member</DialogTitle>
          <DialogDescription>
            Add a user to this allocation. They will see it under their allocations.
          </DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            if (!match) return;
            onSubmit(
              {
                compute_allocation_id: allocationId,
                user_id: match.id,
                start_time: new Date().toISOString(),
                end_time: defaultEndTime ?? undefined,
                membership_status: "ACTIVE",
              },
              role,
            );
          }}
        >
          <div className="space-y-2">
            <Label htmlFor="add-member-user">Email</Label>
            <SuggestInput
              id="add-member-user"
              type="email"
              value={email}
              onValueChange={setEmail}
              emptyMessage={emptyMessage}
              suggestions={suggestions}
              placeholder="researcher@example.edu"
              required
            />
          </div>
          <div className="space-y-2">
            <Label htmlFor="add-member-role">Role</Label>
            <select
              id="add-member-role"
              value={role}
              onChange={(e) =>
                setRole(ASSIGNABLE_PROJECT_ROLES.find((r) => r === e.target.value) ?? role)
              }
              disabled={!canSetRole}
              title={canSetRole ? undefined : requires("projectsWrite")}
              className="h-9 w-full rounded-md border bg-background px-3 text-sm disabled:cursor-not-allowed disabled:opacity-60"
            >
              {ASSIGNABLE_PROJECT_ROLES.map((r) => (
                <option key={r} value={r}>
                  {PROJECT_ROLE_LABELS[r]}
                </option>
              ))}
            </select>
          </div>
          <DialogFooter>
            <Button type="button" variant="outline" onClick={() => onOpenChange(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={isPending || !match}>
              {isPending ? "Adding…" : "Add member"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
