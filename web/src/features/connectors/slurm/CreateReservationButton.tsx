// Licensed to the Apache Software Foundation (ASF) under one
// or more contributor license agreements.  See the NOTICE file
// distributed with this work for additional information
// regarding copyright ownership.  The ASF licenses this file
// to you under the Apache License, Version 2.0 (the
// "License"); you may not use this file except in compliance
// with the License. You may obtain a copy of the License at
//
//   http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing,
// software distributed under the License is distributed on an
// "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
// KIND, either express or implied. See the License for the
// specific language governing permissions and limitations
// under the License.

"use client";

import * as React from "react";
import { toast } from "sonner";
import { Button } from "@/shared/ui/button";
import {
  Dialog,
  DialogContent,
  DialogDescription,
  DialogFooter,
  DialogHeader,
  DialogTitle,
} from "@/shared/ui/dialog";
import { Input } from "@/shared/ui/input";
import { Label } from "@/shared/ui/label";
import { type SlurmProject, useCreateReservation, useReservationOptions } from "./queries";

export function CreateReservationButton({ projects }: { projects: SlurmProject[] }) {
  const [open, setOpen] = React.useState(false);
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        New reservation
      </Button>
      {open ? <CreateReservationDialog projects={projects} close={() => setOpen(false)} /> : null}
    </>
  );
}

function CreateReservationDialog({
  projects,
  close,
}: {
  projects: SlurmProject[];
  close: () => void;
}) {
  const create = useCreateReservation();
  const options = useReservationOptions();
  const [all, setAll] = React.useState(false);
  const error = options.error ?? create.error;

  const field = (name: string, label: string, type?: string) => (
    <div className="space-y-2">
      <Label htmlFor={`reservation-${name}`}>{label}</Label>
      <Input id={`reservation-${name}`} name={name} type={type} required />
    </div>
  );
  const checkbox = (
    name: string,
    value: string,
    { label = value, ...props }: React.ComponentProps<"input"> & { label?: string } = {},
  ) => (
    <label key={value} className="flex items-center gap-1">
      <input type="checkbox" name={name} value={value} {...props} />
      {label}
    </label>
  );

  return (
    <Dialog open onOpenChange={close}>
      <DialogContent className="sm:max-w-lg">
        <DialogHeader>
          <DialogTitle>New reservation</DialogTitle>
          <DialogDescription>Times are in your time zone.</DialogDescription>
        </DialogHeader>
        <form
          className="space-y-4"
          onSubmit={(e) => {
            e.preventDefault();
            const form = new FormData(e.currentTarget);
            const name = String(form.get("name")).trim();
            create.mutate(
              {
                name,
                start_time: new Date(String(form.get("start"))).toISOString(),
                end_time: new Date(String(form.get("end"))).toISOString(),
                project_ids: form.getAll("projects").map(String),
                nodes: form.getAll("nodes").map(String),
                flags: form.getAll("flags").map(String),
              },
              {
                onSuccess: () => {
                  toast.success(`Reservation ${name} created.`);
                  close();
                },
              },
            );
          }}
        >
          {field("name", "Name")}
          <div className="grid grid-cols-2 gap-3">
            {field("start", "Start", "datetime-local")}
            {field("end", "End", "datetime-local")}
          </div>
          <fieldset className="flex max-h-40 flex-wrap gap-x-4 gap-y-1 overflow-y-auto text-sm">
            <legend className="font-medium">Allocations</legend>
            {projects.map((p) => checkbox("projects", p.project_id, { label: p.name }))}
          </fieldset>
          <fieldset className="flex max-h-40 flex-wrap gap-x-4 gap-y-1 overflow-y-auto text-sm">
            <legend className="font-medium">Nodes</legend>
            {checkbox("nodes", "ALL", { onChange: (e) => setAll(e.target.checked) })}
            {options.data?.nodes.map((node) => checkbox("nodes", node, { disabled: all }))}
          </fieldset>
          <fieldset className="flex flex-wrap gap-x-4 gap-y-1 text-sm">
            <legend className="font-medium">Flags</legend>
            {options.data?.flags.map((flag) => checkbox("flags", flag))}
          </fieldset>
          {error ? <p className="text-destructive text-sm">{error.message}</p> : null}
          <DialogFooter>
            <Button type="button" variant="outline" onClick={close}>
              Cancel
            </Button>
            <Button type="submit" disabled={create.isPending}>
              {create.isPending ? "Creating…" : "Create reservation"}
            </Button>
          </DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}
