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

import Link from "next/link";
import * as React from "react";
import { toast } from "sonner";
import { usePermissions } from "@/shared/casl/permissions";
import { Button } from "@/shared/ui/button";
import { Card } from "@/shared/ui/card";
import { CreateReservationButton } from "./CreateReservationButton";
import {
  type SlurmProject,
  type SlurmProjectUpdate,
  useSlurmProjects,
  useUpdateSlurmProject,
} from "./queries";

// SlurmTab shows the QoS and reservations of each project's SLURM account.
export function SlurmTab() {
  const can = usePermissions();
  const { data, error } = useSlurmProjects();
  return (
    <div className="space-y-4">
      <p className="text-sm text-muted-foreground">
        Applies to the SLURM connector's cluster, whichever cluster is selected above.
      </p>
      {error ? <p className="text-sm text-muted-foreground">{error.message}</p> : null}
      {data && can.allocationsWrite ? <CreateReservationButton projects={data} /> : null}
      {data?.map((project) => (
        <ProjectCard key={project.project_id} project={project} />
      ))}
    </div>
  );
}

function ProjectCard({ project }: { project: SlurmProject }) {
  const can = usePermissions();
  const save = useUpdateSlurmProject(project.project_id);
  // Undefined unless editing. It holds only the lists the admin changed.
  const [draft, setDraft] = React.useState<SlurmProjectUpdate>();
  const close = () => setDraft(undefined);

  const picker = (kind: keyof SlurmProjectUpdate, label: string) => {
    const names = draft?.[kind] ?? project[kind].filter((o) => o.assigned).map((o) => o.name);
    return (
      <fieldset className="flex flex-wrap gap-x-4 gap-y-1">
        <legend className="text-muted-foreground">{label}</legend>
        {project[kind].length === 0 ? "None on this cluster" : null}
        {project[kind].map(({ name }) => (
          <label key={name} className="flex items-center gap-1">
            <input
              type="checkbox"
              checked={names.includes(name)}
              disabled={!draft || save.isPending}
              onChange={(e) =>
                setDraft({
                  ...draft,
                  [kind]: e.target.checked ? [...names, name] : names.filter((n) => n !== name),
                })
              }
            />
            {name}
          </label>
        ))}
      </fieldset>
    );
  };

  return (
    <Card role="group" aria-label={project.name} className="gap-3 px-4">
      <div className="flex items-center gap-2">
        <Link
          href={`/projects/${project.project_id}`}
          className="mr-auto font-medium hover:underline"
        >
          {project.name}
        </Link>
        {draft ? (
          <>
            <Button size="sm" variant="outline" disabled={save.isPending} onClick={close}>
              Cancel
            </Button>
            <Button
              size="sm"
              disabled={!(draft.qos || draft.reservations) || save.isPending}
              onClick={() =>
                save.mutate(draft, {
                  onSuccess: () => {
                    toast.success(`${project.name} saved.`);
                    close();
                  },
                  onError: (err) => toast.error(err.message),
                })
              }
            >
              Save
            </Button>
          </>
        ) : can.allocationsWrite ? (
          <Button size="sm" variant="outline" onClick={() => setDraft({})}>
            Edit
          </Button>
        ) : null}
      </div>
      {picker("qos", "QoS")}
      {picker("reservations", "Reservations")}
    </Card>
  );
}
