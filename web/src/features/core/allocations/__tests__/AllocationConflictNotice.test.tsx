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

import { fireEvent, render, screen } from "@testing-library/react";
import { describe, expect, it, vi } from "vitest";
import { zComputeAllocation } from "@/generated/core/zod.gen";
import allocationsFixture from "../__fixtures__/allocations.json";

const past = zComputeAllocation.parse(allocationsFixture[0]);
const renewal = { ...past, id: "renewal", start_time: past.end_time, conflicts_with: past.id };

const mutate = vi.fn();
vi.mock("../queries", () => ({
  useAllocation: (id?: string) => ({ data: id ? past : undefined }),
  useResolveAllocationConflict: () => ({ mutate, isPending: false, error: null }),
}));
vi.mock("@/shared/casl/permissions", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/shared/casl/permissions")>()),
  usePermissions: () => ({ allocationsWrite: true }),
}));

import { AllocationConflictNotice } from "../components/AllocationConflictNotice";

describe("<AllocationConflictNotice />", () => {
  it("sends the allocation to keep", () => {
    render(<AllocationConflictNotice allocation={renewal} />);
    for (const name of ["Keep the earlier one", "Keep the later one"]) {
      fireEvent.click(screen.getByRole("button", { name }));
    }
    expect(mutate.mock.calls.map(([id]) => id)).toEqual([past.id, "renewal"]);
  });

  it("shows nothing without a conflict", () => {
    const { container } = render(<AllocationConflictNotice allocation={past} />);
    expect(container).toBeEmptyDOMElement();
  });
});
