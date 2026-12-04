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

import {
  type UserPrivilege,
  roleDetailResponseSchema,
  rolesResponseSchema,
  userIdentitiesResponseSchema,
  userPrivilegesResponseSchema,
  userRolesResponseSchema,
} from "@/features/core/identity/schemas";
import type { PostUsersByIdRolesData } from "@/generated/core/types.gen";
import {
  type MergeUsersRequest,
  type Role,
  type User,
  type UserIdentity,
  type UserListResponse,
  type UserMergeOption,
  type UserRole,
  zGetUsersByIdResponse,
  zGetUsersMergeResponse,
  zGetUsersResponse,
  zUser,
  zUserRole,
} from "@/generated/core/zod.gen";
import { apiFetch } from "@/shared/api/client";
import { type CreateUserPayload, type RoleDetail, createUserPayloadSchema } from "./schemas";
import type { UserListParams } from "./types";

export async function createUser(payload: CreateUserPayload): Promise<User> {
  const body = createUserPayloadSchema.parse(payload);
  return zUser.parse(await apiFetch("/users", { method: "POST", body }));
}

export async function mergeUsers(body: MergeUsersRequest): Promise<User> {
  return zUser.parse(await apiFetch("/users/merge", { method: "POST", body }));
}

export async function listUsers(params: UserListParams = {}): Promise<UserListResponse> {
  const search = new URLSearchParams();
  if (params.q) search.set("q", params.q);
  if (params.role_id) search.set("role_id", params.role_id);
  if (params.identity_source) search.set("identity_source", params.identity_source);
  if (params.sort) search.set("sort", params.sort);
  if (typeof params.limit === "number") search.set("limit", String(params.limit));
  if (typeof params.offset === "number") search.set("offset", String(params.offset));
  const query = search.toString();
  return zGetUsersResponse.parse(await apiFetch(`/users${query ? `?${query}` : ""}`));
}

export async function getUser(id: string): Promise<User> {
  return zGetUsersByIdResponse.parse(await apiFetch(`/users/${id}`));
}

export async function updatePendingUserEmail(userId: string, email: string): Promise<User> {
  return zUser.parse(await apiFetch(`/users/${userId}/email`, { method: "PUT", body: { email } }));
}

export async function listRolesCatalog(): Promise<Role[]> {
  return rolesResponseSchema.parse(await apiFetch("/roles"));
}

export async function listRolesForUser(userId: string): Promise<UserRole[]> {
  return userRolesResponseSchema.parse(await apiFetch(`/users/${userId}/roles`));
}

export async function listUserIdentities(userId: string): Promise<UserIdentity[]> {
  return userIdentitiesResponseSchema.parse(await apiFetch(`/users/${userId}/user-identities`));
}

export async function listUserMergeChoices(
  survivingUserId: string,
  retiringUserId: string,
): Promise<UserMergeOption[][]> {
  const query = new URLSearchParams({
    surviving_user_id: survivingUserId,
    retiring_user_id: retiringUserId,
  });
  return zGetUsersMergeResponse.parse(await apiFetch(`/users/merge?${query}`));
}

export async function listDirectPrivileges(userId: string): Promise<UserPrivilege[]> {
  return userPrivilegesResponseSchema.parse(await apiFetch(`/users/${userId}/privileges`));
}

export async function getRoleDetail(roleId: string): Promise<RoleDetail> {
  return roleDetailResponseSchema.parse(await apiFetch(`/roles/${roleId}`));
}

export async function assignUserRole(
  userId: string,
  roleId: string,
  reason?: string,
): Promise<UserRole> {
  const trimmed = reason?.trim();
  const body: PostUsersByIdRolesData["body"] = {
    role_id: roleId,
    ...(trimmed ? { reason: trimmed } : {}),
  };
  return zUserRole.parse(
    await apiFetch(`/users/${userId}/roles`, {
      method: "POST",
      body,
    }),
  );
}

export async function removeUserRole(userId: string, roleId: string): Promise<void> {
  await apiFetch(`/users/${userId}/roles/${roleId}`, { method: "DELETE" });
}
