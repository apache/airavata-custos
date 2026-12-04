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
import type { AllocationMembership } from "@/features/core/allocations/schemas";
import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

vi.mock("../queries", () => ({
  useSetMemberQoS: () => ({ mutate: vi.fn(), isPending: false, error: null }),
  useClusterQoSNames: () => ["debug"],
}));
vi.mock("@/features/core/allocations/queries", () => ({
  useAllocation: () => ({ data: undefined }),
}));
vi.mock("@/shared/casl/permissions", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/shared/casl/permissions")>()),
  usePermissions: () => ({}),
}));

import { MemberQoSDialog } from "../components/MemberQoS";

const member: AllocationMembership = {
  id: "m-1",
  compute_allocation_id: "alloc-001",
  user_id: "u-1",
  role: "MEMBER",
  membership_status: "ACTIVE",
  start_time: "2026-04-01T00:00:00Z",
  end_time: "2027-03-31T00:00:00Z",
  resource_limits: [],
};

const renderDialog = (own: string[] | null) =>
  render(<MemberQoSDialog member={member} own={own} canInherit={false} onOpenChange={vi.fn()} />);

describe("<MemberQoSDialog /> on an allocation without QoS", () => {
  it("lets a member who inherits return to inheriting", () => {
    renderDialog(null);
    fireEvent.click(screen.getByRole("radio", { name: "Set for member" }));
    expect(screen.getByRole("radio", { name: "Inherit allocation" })).toBeEnabled();
  });

  it("keeps a member's own QoS from being dropped", () => {
    renderDialog(["debug"]);
    expect(screen.getByRole("radio", { name: "Inherit allocation" })).toBeDisabled();
  });
});
