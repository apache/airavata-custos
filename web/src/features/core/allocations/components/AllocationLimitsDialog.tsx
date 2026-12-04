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

import {
  ResourceLimitsEditor,
  resourceLimitsPayload,
} from "@/features/core/clusters/components/ResourceLimitsEditor";
import type { ComputeAllocation } from "@/generated/core/zod.gen";
import { SaveDialog } from "@/shared/ui/ConfirmDialog";
import * as React from "react";
import { toast } from "sonner";
import { useSetAllocationResourceLimits } from "../queries";

// Mounted only while open, so the fields start from the current settings each time.
export function AllocationLimitsDialog({
  allocation,
  onOpenChange,
}: {
  allocation: ComputeAllocation;
  onOpenChange: (open: boolean) => void;
}) {
  const save = useSetAllocationResourceLimits(allocation.id);
  const [limits, setLimits] = React.useState(allocation.resource_limits ?? []);
  return (
    <SaveDialog
      title="Resource limits"
      description="Members inherit these limits unless set for a member."
      save={save}
      onOpenChange={onOpenChange}
      onSave={() =>
        save.mutate(resourceLimitsPayload(limits), {
          onSuccess: () => {
            toast.success("Limits saved.");
            onOpenChange(false);
          },
        })
      }
    >
      <ResourceLimitsEditor limits={limits} onChange={setLimits} />
    </SaveDialog>
  );
}
