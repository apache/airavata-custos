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

import { clusterAccountKeys } from "@/features/core/cluster-accounts/queries";
import { identityKeys } from "@/features/core/identity/queries";
import type { Role, User, UserRole } from "@/generated/core/zod.gen";
import { useDebounce } from "@/shared/hooks/useDebounce";
import {
  keepPreviousData,
  skipToken,
  useMutation,
  useQueries,
  useQuery,
  useQueryClient,
} from "@tanstack/react-query";
import {
  assignUserRole,
  createUser,
  getRoleDetail,
  getUser,
  listDirectPrivileges,
  listRolesCatalog,
  listRolesForUser,
  listUserIdentities,
  listUserMergeChoices,
  listUsers,
  mergeUsers,
  removeUserRole,
  updatePendingUserEmail,
} from "./api";
import type { CreateUserPayload } from "./schemas";
import type {
  RoleWithPrivileges,
  UpdateUserRolesInput,
  UserListParams,
  UserManagementRow,
} from "./types";

export const userKeys = {
  all: ["users"] as const,
  list: (params: UserListParams = {}) => [...userKeys.all, "list", params] as const,
  detail: (userId: string) => [...userKeys.all, "detail", userId] as const,
  rolesCatalog: () => [...userKeys.all, "roles-catalog"] as const,
  roles: (userId: string) => [...userKeys.all, "roles", userId] as const,
  identities: (userId: string) => [...userKeys.all, "identities", userId] as const,
  directPrivileges: (userId: string) => [...userKeys.all, "direct-privileges", userId] as const,
  roleDetail: (roleId: string) => [...userKeys.all, "role-detail", roleId] as const,
};

const DEFAULTS = {
  staleTime: 30_000,
  gcTime: 300_000,
  refetchOnWindowFocus: false,
} as const;

type RoleUpdateOperations = {
  assign: (userId: string, roleId: string, reason?: string) => Promise<unknown>;
  remove: (userId: string, roleId: string) => Promise<unknown>;
};

const defaultRoleUpdateOperations: RoleUpdateOperations = {
  assign: assignUserRole,
  remove: removeUserRole,
};

function errorMessage(error: unknown): string {
  return error instanceof Error ? error.message : String(error);
}

export async function applyUserRoleChanges(
  { userId, currentRoleIds, desiredRoleIds, reason }: UpdateUserRolesInput,
  operations: RoleUpdateOperations = defaultRoleUpdateOperations,
): Promise<void> {
  const current = new Set(currentRoleIds);
  const desired = new Set(desiredRoleIds);
  const changes = [
    ...[...desired]
      .filter((roleId) => !current.has(roleId))
      .map((roleId) => ({
        apply: () => operations.assign(userId, roleId, reason),
        rollback: () => operations.remove(userId, roleId),
      })),
    ...[...current]
      .filter((roleId) => !desired.has(roleId))
      .map((roleId) => ({
        apply: () => operations.remove(userId, roleId),
        rollback: () => operations.assign(userId, roleId),
      })),
  ];
  const applied: typeof changes = [];

  try {
    for (const change of changes) {
      await change.apply();
      applied.push(change);
    }
  } catch (error) {
    const rollbackFailures: unknown[] = [];
    for (const change of [...applied].reverse()) {
      try {
        await change.rollback();
      } catch (rollbackError) {
        rollbackFailures.push(rollbackError);
      }
    }

    if (rollbackFailures.length > 0) {
      throw new Error(
        `Role update partially failed, and rollback could not fully restore the previous roles. Refresh to see the current assignments. Original error: ${errorMessage(error)}`,
      );
    }
    if (applied.length > 0) {
      throw new Error(
        `Role update failed; completed changes were rolled back. ${errorMessage(error)}`,
      );
    }
    throw error;
  }
}

export function useCreateUser() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (payload: CreateUserPayload) => createUser(payload),
    onSuccess: () => client.invalidateQueries({ queryKey: userKeys.all }),
  });
}

export function useMergeUsers() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: mergeUsers,
    onSuccess: () =>
      Promise.all([
        client.invalidateQueries({ queryKey: userKeys.all }),
        client.invalidateQueries({ queryKey: clusterAccountKeys.all }),
        client.invalidateQueries({ queryKey: ["allocations"] }),
        client.invalidateQueries({ queryKey: ["projects"] }),
      ]),
  });
}

// The choices of merging the two users; no data until both are chosen.
export function useUserMergeChoices(survivor: User | undefined, retiring: User | undefined) {
  const [survivingId, retiringId] = [survivor?.id, retiring?.id];
  return useQuery({
    queryKey: [...userKeys.all, "merge", survivingId, retiringId],
    queryFn:
      survivingId && retiringId ? () => listUserMergeChoices(survivingId, retiringId) : skipToken,
    staleTime: 0,
  });
}

export function useUpdatePendingUserEmail() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: ({ userId, email }: { userId: string; email: string }) =>
      updatePendingUserEmail(userId, email),
    onSuccess: () => client.invalidateQueries({ queryKey: userKeys.all }),
  });
}

export function useUsers(params: UserListParams = {}, options: { enabled?: boolean } = {}) {
  return useQuery({
    queryKey: userKeys.list(params),
    queryFn: () => listUsers(params),
    placeholderData: keepPreviousData,
    enabled: options.enabled ?? true,
    ...DEFAULTS,
  });
}

export function useRolesCatalog(enabled: boolean) {
  return useQuery({
    queryKey: userKeys.rolesCatalog(),
    queryFn: listRolesCatalog,
    enabled,
    ...DEFAULTS,
  });
}

export function useUserRoles(userId: string | undefined, enabled: boolean) {
  return useQuery({
    queryKey: userId ? userKeys.roles(userId) : [...userKeys.all, "roles", "none"],
    queryFn: userId ? () => listRolesForUser(userId) : skipToken,
    enabled,
    ...DEFAULTS,
  });
}

export function useUserIdentities(userId: string | undefined, enabled = true) {
  return useQuery({
    queryKey: userId ? userKeys.identities(userId) : [...userKeys.all, "identities", "none"],
    queryFn: userId ? () => listUserIdentities(userId) : skipToken,
    enabled,
    ...DEFAULTS,
  });
}

export function useDirectPrivileges(userId: string | undefined, enabled: boolean) {
  return useQuery({
    queryKey: userId
      ? userKeys.directPrivileges(userId)
      : [...userKeys.all, "direct-privileges", "none"],
    queryFn: userId ? () => listDirectPrivileges(userId) : skipToken,
    enabled,
    ...DEFAULTS,
  });
}

export function useRoleDetails(
  roleIds: string[],
  enabled: boolean,
): { roles: RoleWithPrivileges[]; isLoading: boolean; isError: boolean } {
  const stableIds = Array.from(new Set(roleIds.filter(Boolean))).sort();
  const results = useQueries({
    queries: stableIds.map((roleId) => ({
      queryKey: userKeys.roleDetail(roleId),
      queryFn: () => getRoleDetail(roleId),
      enabled,
      ...DEFAULTS,
    })),
  });

  const roles = results.flatMap((result) => {
    if (!result.data) return [];
    return [{ ...result.data.role, privileges: result.data.privileges }];
  });
  return {
    roles,
    isLoading: enabled && results.some((result) => result.isLoading),
    isError: enabled && results.some((result) => result.isError),
  };
}

export function useUserPageDetails(
  users: User[],
  rolesCatalog: Role[],
  canManageRoles: boolean,
): UserManagementRow[] {
  const identityResults = useQueries({
    queries: users.map((user) => ({
      queryKey: userKeys.identities(user.id),
      queryFn: () => listUserIdentities(user.id),
      ...DEFAULTS,
    })),
  });
  const roleResults = useQueries({
    queries: users.map((user) => ({
      queryKey: userKeys.roles(user.id),
      queryFn: () => listRolesForUser(user.id),
      enabled: canManageRoles,
      ...DEFAULTS,
    })),
  });
  const roleById = new Map(rolesCatalog.map((role) => [role.id, role]));

  return users.map((user, index) => {
    const identitiesQuery = identityResults[index];
    const rolesQuery = roleResults[index];
    const roles = canManageRoles
      ? (rolesQuery?.data ?? []).flatMap((grant) => {
          const role = roleById.get(grant.role_id);
          return role ? [role] : [];
        })
      : [];
    return {
      ...user,
      roles,
      identities: identitiesQuery?.data ?? [],
      rolesLoading: canManageRoles && Boolean(rolesQuery?.isLoading),
      identitiesLoading: Boolean(identitiesQuery?.isLoading),
      rolesError: canManageRoles && Boolean(rolesQuery?.isError),
      identitiesError: Boolean(identitiesQuery?.isError),
    };
  });
}

export function useUpdateUserRoles() {
  const client = useQueryClient();
  return useMutation({
    mutationFn: (input: UpdateUserRolesInput) => applyUserRoleChanges(input),
    onSuccess: (_data, { userId, desiredRoleIds }) => {
      client.setQueryData<UserRole[]>(userKeys.roles(userId), (currentGrants = []) =>
        desiredRoleIds.map(
          (roleId) =>
            currentGrants.find((grant) => grant.role_id === roleId) ?? {
              user_id: userId,
              role_id: roleId,
              granted_at: new Date().toISOString(),
              granted_by: null,
              reason: null,
            },
        ),
      );
    },
    onSettled: (_data, _error, variables) =>
      Promise.all([
        client.invalidateQueries({ queryKey: userKeys.roles(variables.userId) }),
        // Lists filtered by role must drop or add this user.
        client.invalidateQueries({ queryKey: [...userKeys.all, "list"] }),
        client.invalidateQueries({ queryKey: clusterAccountKeys.all }),
        client.invalidateQueries({ queryKey: identityKeys.privileges() }),
        client.invalidateQueries({ queryKey: identityKeys.access(variables.userId) }),
      ]).then(() => undefined),
  });
}

// Debounced server search behind an email field; `match` is the user whose email equals the typed text.
export function useUserEmailSearch(email: string, enabled: boolean) {
  const typed = email.trim();
  const query = useDebounce(typed, 200);
  const users = useUsers({ q: query, limit: 8 }, { enabled: enabled && query.length > 0 });
  const found = query === typed ? (users.data?.items ?? []) : [];
  return {
    suggestions: found.map((u) => ({
      value: u.email,
      detail: [u.first_name, u.last_name].filter(Boolean).join(" "),
    })),
    match: found.find((u) => u.email.toLowerCase() === typed.toLowerCase()),
    emptyMessage: !typed
      ? "Type to search"
      : query === typed && !users.isFetching
        ? "No user with this email."
        : "Searching…",
  };
}

export function useUsersById(ids: string[], enabled: boolean) {
  return useQueries({
    queries: ids.map((id) => ({
      queryKey: userKeys.detail(id),
      queryFn: () => getUser(id),
      enabled,
      ...DEFAULTS,
    })),
    combine: (results) => ({
      users: results.flatMap((r) => (r.data ? [r.data] : [])),
      isLoading: results.some((r) => r.isLoading),
      error: results.find((r) => r.error)?.error ?? null,
    }),
  });
}
