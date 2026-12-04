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

import { useAbility } from "./AbilityProvider";

// Each flag mirrors the privilege the backend route behind an action requires, so a disabled
// control and a 403 never disagree.
const PERMISSIONS = {
  projectsWrite: { action: "manage", subject: "Project", privilege: "core:projects:write" },
  allocationsRead: { action: "read", subject: "Allocation", privilege: "core:allocations:read" },
  allocationsWrite: {
    action: "manage",
    subject: "Allocation",
    privilege: "core:allocations:write",
  },
  usersRead: { action: "read", subject: "User", privilege: "core:users:read" },
  clustersRead: { action: "read", subject: "Cluster", privilege: "core:clusters:read" },
  clustersWrite: { action: "manage", subject: "Cluster", privilege: "core:clusters:write" },
  eventsManage: { action: "manage", subject: "EventDelivery", privilege: "core:events:manage" },
  tracesRead: { action: "read", subject: "Trace", privilege: "core:traces:read" },
} as const;

type Permission = keyof typeof PERMISSIONS;

export function usePermissions(): Record<Permission, boolean> {
  const ability = useAbility();
  const can = (p: Permission) => ability.can(PERMISSIONS[p].action, PERMISSIONS[p].subject);
  return {
    projectsWrite: can("projectsWrite"),
    allocationsRead: can("allocationsRead"),
    allocationsWrite: can("allocationsWrite"),
    usersRead: can("usersRead"),
    clustersRead: can("clustersRead"),
    clustersWrite: can("clustersWrite"),
    eventsManage: can("eventsManage"),
    tracesRead: can("tracesRead"),
  };
}

export function requires(...permissions: Permission[]): string {
  return `Requires ${permissions.map((p) => PERMISSIONS[p].privilege).join(" and ")}`;
}

export function requiresAny(...permissions: Permission[]): string {
  return `Requires ${permissions.map((p) => PERMISSIONS[p].privilege).join(" or ")}`;
}
