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

import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";
import { z } from "zod";
import { apiFetch } from "@/shared/api/client";

const optionSchema = z.array(z.object({ name: z.string(), assigned: z.boolean() }));
const projectSchema = z.object({
  project_id: z.string(),
  name: z.string(),
  qos: optionSchema,
  reservations: optionSchema,
});
export type SlurmProject = z.infer<typeof projectSchema>;
// Each list replaces the project's current one.
export type SlurmProjectUpdate = { qos?: string[]; reservations?: string[] };

const queryKey = ["slurm", "projects"];

export function useSlurmProjects() {
  return useQuery({
    queryKey,
    queryFn: async () => z.array(projectSchema).parse(await apiFetch("/connectors/slurm/projects")),
  });
}

function useSlurmMutation<T>(method: "PUT" | "POST", path: string) {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (body: T) => apiFetch(`/connectors/slurm/${path}`, { method, body }),
    // A failed save may have applied some of the changes.
    onSettled: () => client.invalidateQueries({ queryKey }),
  });
}

export const useUpdateSlurmProject = (projectId: string) =>
  useSlurmMutation<SlurmProjectUpdate>("PUT", `projects/${projectId}`);

const reservationOptionsSchema = z.object({
  nodes: z.array(z.string()),
  flags: z.array(z.string()),
});
type NewReservation = z.infer<typeof reservationOptionsSchema> & {
  name: string;
  project_ids: string[];
  start_time: string;
  end_time: string;
};

export function useReservationOptions() {
  return useQuery({
    queryKey: ["slurm", "reservation-options"],
    queryFn: async () =>
      reservationOptionsSchema.parse(await apiFetch("/connectors/slurm/reservation-options")),
  });
}

export const useCreateReservation = () => useSlurmMutation<NewReservation>("POST", "reservations");
