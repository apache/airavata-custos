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

import type { ComputeAllocation } from "@/generated/core/zod.gen";
import { render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";

const members = [
  {
    id: "m-1",
    compute_allocation_id: "alloc-001",
    user_id: "u-1",
    display_name: "Paula Ivey",
    email: "paula@sample.example.edu",
    role: "PI",
    membership_status: "ACTIVE",
  },
  {
    id: "m-2",
    compute_allocation_id: "alloc-001",
    user_id: "u-2",
    display_name: "Carl Osei",
    email: "carl@sample.example.edu",
    role: "CO_PI",
    membership_status: "ACTIVE",
  },
  {
    id: "m-3",
    compute_allocation_id: "alloc-001",
    user_id: "u-3",
    display_name: "Mina Frey",
    email: "mina@sample.example.edu",
    role: "MEMBER",
    membership_status: "ACTIVE",
    resource_limits: [{ resource_type: "gres/gpu", limit: 8 }],
  },
];

const mutation = { mutate: vi.fn(), isPending: false };
vi.mock("@/features/core/users/components/UserDetailsDrawer", () => ({
  UserDetailsDrawer: () => null,
}));
vi.mock("../queries", () => ({
  useAllocationMembers: () => ({ data: members, isLoading: false, error: null, refetch: vi.fn() }),
  useAddMember: () => mutation,
  useSetMemberStatus: () => mutation,
  useSetMemberResourceLimits: () => mutation,
}));
vi.mock("@/features/core/projects/queries", () => ({
  useUpdateProjectMember: () => mutation,
}));
vi.mock("@/features/core/users/queries", () => ({
  useUserEmailSearch: () => ({ suggestions: [], match: undefined, emptyMessage: "" }),
}));

import { AllocationMembersTab } from "../components/AllocationMembersTab";

const allocation: ComputeAllocation = {
  id: "alloc-001",
  project_id: "project-001",
  name: "Test Allocation",
  status: "ACTIVE",
  compute_cluster_id: "cluster-001",
  initial_su_amount: 100000,
  start_time: "2026-04-01T00:00:00Z",
  end_time: "2027-03-31T00:00:00Z",
  posix_group: null,
  group_provisioned_at: null,
  resource_limits: [],
};

describe("<AllocationMembersTab />", () => {
  it("offers no Edit or Deactivate for PI or Co-PI members", () => {
    render(
      <AllocationMembersTab allocation={allocation} canEditAccess canEditRoles canSearchUsers />,
    );
    for (const name of ["Paula Ivey", "Carl Osei"]) {
      expect(screen.queryByRole("button", { name: `Edit ${name}` })).not.toBeInTheDocument();
      expect(screen.queryByRole("button", { name: `Deactivate ${name}` })).not.toBeInTheDocument();
    }
    expect(screen.getByRole("button", { name: "Edit Mina Frey" })).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Deactivate Mina Frey" })).toBeInTheDocument();
  });

  it("disables each action whose privilege is missing", () => {
    render(
      <AllocationMembersTab
        allocation={allocation}
        canEditAccess={false}
        canEditRoles
        canSearchUsers
      />,
    );
    expect(screen.getByRole("button", { name: "Deactivate Mina Frey" })).toBeDisabled();
    expect(screen.getByRole("button", { name: "Edit Mina Frey" })).toBeEnabled();
    expect(screen.getByRole("button", { name: "+ Add member" })).toBeDisabled();
  });

  it("shows the member's own limits and a connector's column", () => {
    render(
      <AllocationMembersTab
        allocation={allocation}
        canEditAccess
        canEditRoles
        canSearchUsers
        extraColumns={[{ key: "extra", header: "Extra", cell: (row) => `extra ${row.id}` }]}
      />,
    );
    expect(screen.getByText("Limit: gres/gpu=8")).toBeInTheDocument();
    expect(screen.getByText("extra m-3")).toBeInTheDocument();
  });
});
