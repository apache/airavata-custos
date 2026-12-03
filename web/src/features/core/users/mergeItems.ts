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

// The items of two users as GET /users/merge groups them: the merged user keeps one item of a choice of several and of an allocation membership.

import type { User, UserMergeOption } from "@/generated/core/zod.gen";
import { skipToken, useQuery } from "@tanstack/react-query";
import { listUserMergeChoices } from "./api";
import { userKeys } from "./queries";

export const MERGE_ITEM_KINDS: { kind: UserMergeOption["kind"]; title: string }[] = [
  { kind: "user_identity", title: "Identities" },
  { kind: "compute_cluster_user", title: "Cluster accounts" },
  { kind: "compute_allocation_membership", title: "Allocation memberships" },
  { kind: "project_role", title: "Project roles" },
  { kind: "privilege", title: "Privileges" },
  { kind: "role", title: "Roles" },
];

// The choices of merging the two users; no data until both are chosen and loaded.
export function useUserMergeChoices(survivor: User | undefined, retiring: User | undefined) {
  const [survivingId, retiringId] = [survivor?.id, retiring?.id];
  return useQuery({
    queryKey: [...userKeys.all, "merge", survivingId, retiringId],
    queryFn:
      survivingId && retiringId && survivingId !== retiringId
        ? () => listUserMergeChoices(survivingId, retiringId)
        : skipToken,
    staleTime: 0,
  });
}
