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

import type { User, UserMergeOption } from "@/generated/core/zod.gen";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { MergeUsersDialog } from "../MergeUsersDialog";

const survivor: User = {
  id: "survivor",
  organization_id: "org-1",
  first_name: "Surviving",
  last_name: "User",
  email: "survivor@example.edu",
  status: "ACTIVE",
  type: "CLUSTER_LOCAL",
  created_at: "2026-01-01T00:00:00Z",
};

const account = (id: string, userId = "retiring"): UserMergeOption => ({
  kind: "compute_cluster_user",
  id,
  label: id,
  detail: "",
  user_id: userId,
});

function renderDialog(choices: UserMergeOption[][] | undefined) {
  const onConfirm = vi.fn();
  render(
    <MergeUsersDialog
      survivor={survivor}
      choices={choices}
      userFields={null}
      onOpenChange={() => {}}
      onConfirm={onConfirm}
      isPending={false}
      error={undefined}
    />,
  );
  return { onConfirm, confirm: screen.getByRole("button", { name: "Merge users" }) };
}

describe("MergeUsersDialog", () => {
  it("waits for the admin to pick between two accounts on one cluster", () => {
    const { onConfirm, confirm } = renderDialog([
      [account("s-shared", "survivor"), account("r-shared")],
      [account("r-own")],
      [account("r-other")],
    ]);
    expect(confirm).toBeDisabled();

    fireEvent.click(screen.getByRole("radio", { name: /r-shared/ }));
    fireEvent.click(screen.getByRole("checkbox", { name: /r-other/ }));
    fireEvent.click(confirm);
    expect(onConfirm).toHaveBeenCalledWith(["r-shared", "r-own"], ["s-shared", "r-other"]);
  });

  it("keeps a lone allocation membership", () => {
    const { onConfirm, confirm } = renderDialog([
      [{ ...account("m-own"), kind: "compute_allocation_membership" }],
    ]);
    const membership = screen.getByRole("radio", { name: /m-own/ });
    expect(membership).toBeChecked();

    fireEvent.click(membership);
    fireEvent.click(confirm);
    expect(onConfirm).toHaveBeenCalledWith(["m-own"], []);
  });

  it("waits for the items to load", () => {
    expect(renderDialog(undefined).confirm).toBeDisabled();
  });
});
