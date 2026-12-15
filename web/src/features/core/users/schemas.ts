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

import type { roleDetailResponseSchema } from "@/features/core/identity/schemas";
import { type User, zPostUsersBody } from "@/generated/core/zod.gen";
import type { z } from "zod";

export const createUserPayloadSchema = zPostUsersBody.required({ email: true });

export type RoleDetail = z.infer<typeof roleDetailResponseSchema>;
export type CreateUserPayload = z.infer<typeof createUserPayloadSchema>;

// The present first and last names joined by a space; empty when neither is set.
export function firstLastName(user: { first_name?: string | null; last_name?: string | null }) {
  return [user.first_name, user.last_name].filter(Boolean).join(" ");
}

// firstLastName, or the email when neither name is set.
export function firstLastNameOrEmail(user: User): string {
  return firstLastName(user) || user.email;
}
