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
import { deliveryFixtures } from "../__fixtures__/deliveries";

const retry = { mutate: vi.fn(), isPending: false };
const paused = deliveryFixtures.find((d) => d.conflict) as (typeof deliveryFixtures)[number];
const overridable = {
  ...paused,
  id: "dlv-conflict-2",
  conflict: paused.conflict?.filter((d) => !d.ephemeral),
};

vi.mock("../queries", () => ({
  useConflictedDeliveries: () => ({ data: [paused, overridable], isLoading: false, error: null }),
  useRetryDelivery: () => retry,
}));
vi.mock("@/shared/casl/permissions", () => ({
  usePermissions: () => ({ eventsManage: true }),
  requires: () => "",
}));

import { ConflictsTab } from "../components/ConflictsTab";

describe("<ConflictsTab />", () => {
  it("re-checks or overrides the paused delivery, and never overrides an ephemeral diff", () => {
    render(<ConflictsTab />);
    const checks = screen.getAllByRole("button", { name: "Re-check endpoint" });
    const overrides = screen.getAllByRole("button", { name: "Allow override" });

    fireEvent.click(checks[0] as HTMLElement);
    expect(retry.mutate).toHaveBeenCalledWith(
      { id: paused.id, override: false },
      expect.anything(),
    );
    expect(overrides[0]).toBeDisabled();
    fireEvent.click(overrides[1] as HTMLElement);
    expect(retry.mutate).toHaveBeenCalledWith(
      { id: "dlv-conflict-2", override: true },
      expect.anything(),
    );
  });
});
