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

// The admin's review of a user merge: the admin ticks the items to keep, picks one of rivals, then confirms.
// A lone allocation membership is kept: its radio has no alternative.

import type { User, UserMergeOption } from "@/generated/core/zod.gen";
import { Button } from "@/shared/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/shared/ui/dialog";
import * as React from "react";

const MERGE_ITEM_KINDS: { kind: UserMergeOption["kind"]; title: string }[] = [
  { kind: "user_identity", title: "Identities" },
  { kind: "compute_cluster_user", title: "Compute cluster users" },
  { kind: "compute_allocation_membership", title: "Allocation memberships" },
  { kind: "project_role", title: "Project roles" },
  { kind: "privilege", title: "Privileges" },
  { kind: "role", title: "Roles" },
  { kind: "agreement_acceptance", title: "Agreement acceptances" },
  { kind: "compute_allocation_usage", title: "Allocation usage" },
];

export type MergeUsersDialogProps = {
  survivor: User | undefined;
  // The items of both users, grouped where only one can be kept; undefined until they have loaded.
  choices: UserMergeOption[][] | undefined;
  // Fields that pick the two users.
  userFields: React.ReactNode;
  onOpenChange: (open: boolean) => void;
  onConfirm: (kept: string[], dropped: string[]) => void;
  isPending: boolean;
  error: string | undefined;
};

export function MergeUsersDialog({
  survivor,
  choices,
  userFields,
  onOpenChange,
  onConfirm,
  isPending,
  error,
}: MergeUsersDialogProps) {
  // The id kept of each choice, or null for none, by the choice's first id.
  const [picks, setPicks] = React.useState<Record<string, string | null>>({});
  // A lone item starts kept; of rivals the admin picks one.
  const keptOf = (choice: UserMergeOption[]) => {
    const first = choice[0]?.id ?? "";
    return first in picks ? picks[first] : choice.length === 1 ? first : undefined;
  };
  const kept = (choices ?? []).flatMap((choice) => keptOf(choice) ?? []);
  const ready = choices?.every((choice) => keptOf(choice) !== undefined) ?? false;

  return (
    <Dialog open onOpenChange={onOpenChange}>
      <DialogContent className="max-h-[90vh] overflow-y-auto sm:max-w-2xl">
        <DialogHeader>
          <DialogTitle>Merge users</DialogTitle>
          <DialogDescription>
            The surviving user ends with the selected items. The others are deleted, and a dropped
            compute cluster user or membership is also removed from the cluster. Projects the retiring
            user leads move to the surviving user, and the retiring user becomes MERGED. This cannot
            be undone, and your name is recorded as the admin who merged them.
          </DialogDescription>
        </DialogHeader>
        {userFields}
        {MERGE_ITEM_KINDS.map(({ kind, title }) =>
          choices?.some((choice) => choice[0]?.kind === kind) ? (
            <section key={kind} className="space-y-1 text-sm">
              <h3 className="font-medium">{title}</h3>
              {choices.map((choice) =>
                choice[0]?.kind !== kind ? null : (
                  <fieldset key={choice[0]?.id} className="space-y-1 border-t py-1">
                    {choice.map((option) => (
                      <label key={option.id} className="flex items-center gap-2">
                        <input
                          type={
                            choice.length > 1 || kind === "compute_allocation_membership"
                              ? "radio"
                              : "checkbox"
                          }
                          name={choice[0]?.id}
                          checked={keptOf(choice) === option.id}
                          onChange={(e) =>
                            setPicks({
                              ...picks,
                              [choice[0]?.id ?? ""]: e.target.checked ? option.id : null,
                            })
                          }
                        />
                        <span className="break-all">
                          {option.label}{" "}
                          <span className="text-muted-foreground text-xs">
                            {[
                              option.user_id === survivor?.id ? "Surviving user" : "Retiring user",
                              option.detail,
                            ]
                              .filter(Boolean)
                              .join(" · ")}
                          </span>
                        </span>
                      </label>
                    ))}
                  </fieldset>
                ),
              )}
            </section>
          ) : null,
        )}
        {error ? (
          <p role="alert" className="text-destructive text-sm">
            {error}
          </p>
        ) : null}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button
            disabled={!ready || isPending}
            onClick={() =>
              onConfirm(
                kept,
                (choices ?? []).flatMap((choice) =>
                  choice.map((o) => o.id).filter((id) => !kept.includes(id)),
                ),
              )
            }
          >
            {isPending ? "Merging…" : "Merge users"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}
