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

import * as React from "react";
import { toast } from "sonner";
import { Button } from "@/shared/ui/button";
import { ErrorState } from "@/shared/ui/ErrorState";
import { Input } from "@/shared/ui/input";
import { useQoSGrant, useSetQoSGrant } from "../queries";

// QoSGrantEditor sets the QoS an allocation is granted, as names separated by commas. Its members inherit them.
export function QoSGrantEditor({
  allocationId,
  canEdit,
}: {
  allocationId: string;
  canEdit: boolean;
}) {
  const query = useQoSGrant(allocationId);
  const save = useSetQoSGrant(allocationId);
  const [text, setText] = React.useState<string>();
  if (query.error)
    return <ErrorState message={query.error.message} onRetry={() => query.refetch()} />;
  const shown = text ?? (query.data ?? []).join(", ");
  return (
    <form
      className="flex flex-wrap items-center gap-2"
      onSubmit={(e) => {
        e.preventDefault();
        const qos = shown
          .split(",")
          .map((name) => name.trim())
          .filter(Boolean);
        save.mutate(qos, {
          onSuccess: () => {
            setText(undefined);
            toast.success("QoS saved.");
          },
          onError: (err) => toast.error(err.message),
        });
      }}
    >
      <Input
        aria-label="QoS"
        className="w-80"
        placeholder="Inherited"
        value={shown}
        disabled={!canEdit || query.isLoading}
        onChange={(e) => setText(e.target.value)}
      />
      {canEdit ? (
        <Button type="submit" size="sm" disabled={save.isPending || text === undefined}>
          Save QoS
        </Button>
      ) : null}
    </form>
  );
}
