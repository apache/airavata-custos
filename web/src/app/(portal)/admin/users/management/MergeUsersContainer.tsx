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

import { useUserMergeChoices } from "@/features/core/users/mergeItems";
import { useMergeUsers, useUserEmailSearch } from "@/features/core/users/queries";
import { SuggestInput } from "@/shared/ui/SuggestInput";
import { Label } from "@/shared/ui/label";
import * as React from "react";
import { toast } from "sonner";
import { MergeUsersDialog } from "./MergeUsersDialog";

// The user whose email the admin types.
function useMergeUser() {
  const [email, setEmail] = React.useState("");
  const search = useUserEmailSearch(email, true);
  return { user: search.match, email, setEmail, search };
}

export function MergeUsersContainer({ onClose }: { onClose: () => void }) {
  const survivor = useMergeUser();
  const retiring = useMergeUser();
  const choices = useUserMergeChoices(survivor.user, retiring.user);
  const merge = useMergeUsers();
  const fields = [
    { label: "Surviving user email", ...survivor },
    { label: "Retiring user email", ...retiring },
  ];

  return (
    <MergeUsersDialog
      survivor={survivor.user}
      choices={choices.data}
      userFields={fields.map((f) => (
        <div key={f.label} className="space-y-1">
          <Label htmlFor={f.label}>{f.label}</Label>
          <SuggestInput
            id={f.label}
            value={f.email}
            onValueChange={f.setEmail}
            suggestions={f.search.suggestions}
            emptyMessage={f.search.emptyMessage}
          />
        </div>
      ))}
      onOpenChange={(open) => {
        if (!open) onClose();
      }}
      onConfirm={(kept, dropped) => {
        if (!survivor.user || !retiring.user) return;
        merge.mutate(
          {
            surviving_user_id: survivor.user.id,
            retiring_user_id: retiring.user.id,
            kept,
            dropped,
          },
          {
            onSuccess: () => {
              toast.success(`Merged ${retiring.user?.email} into ${survivor.user?.email}`);
              onClose();
            },
          },
        );
      }}
      isPending={merge.isPending}
      error={merge.error?.message ?? choices.error?.message}
    />
  );
}
