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

vi.mock("../queries", () => ({ useUserName: () => ({ data: undefined }) }));
vi.mock("@/features/core/audit/components/ViewTraceLink", () => ({ ViewTraceLink: () => null }));

import { DeliveryDetailDrawer } from "../components/DeliveryDetailDrawer";

const paused = deliveryFixtures.find((d) => d.conflict) as (typeof deliveryFixtures)[number];

function renderDrawer(onRetry = vi.fn()) {
  render(
    <DeliveryDetailDrawer
      open
      onOpenChange={() => {}}
      delivery={paused}
      isLoading={false}
      error={null}
      canRetry
      confirmRetryOnOpen={false}
      isRetrying={false}
      onRetry={onRetry}
      onRefresh={() => {}}
    />,
  );
  return onRetry;
}

describe("<DeliveryDetailDrawer />", () => {
  it("shows a conflict's diffs and resolves it either way", () => {
    const onRetry = renderDrawer();
    expect(screen.getByText("quota")).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Custos wins" }));
    expect(onRetry).toHaveBeenLastCalledWith("custos");
    fireEvent.click(screen.getByRole("button", { name: "Endpoint wins" }));
    expect(onRetry).toHaveBeenLastCalledWith("endpoint");
  });
});
