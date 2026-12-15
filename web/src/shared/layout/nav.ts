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
  Activity,
  Blocks,
  Building2,
  ChartColumn,
  ClipboardList,
  FolderKanban,
  HardDrive,
  KeyRound,
  type LucideIcon,
  ScrollText,
  Send,
  SquareTerminal,
  UserCog,
} from "lucide-react";

export type AbilityCheck = { action: string; subject: string };

export type NavGroup = "allocations" | "access" | "admin";

export type NavItem = {
  href: string;
  label: string;
  icon: LucideIcon;
  group: NavGroup;
  children?: Array<{ href: string; label: string; marker: string }>;
  ability?: AbilityCheck;
  // The connector type that serves the page.
  connector?: string;
};

export const NAV_GROUP_LABELS: Record<NavGroup, string> = {
  allocations: "My allocations",
  access: "My access",
  admin: "Site administration",
};

export const portalNav: NavItem[] = [
  // No ability gates on this group: the backend scopes these reads to the
  // caller's own memberships.
  {
    href: "/projects",
    label: "Projects",
    icon: FolderKanban,
    group: "allocations",
    children: [
      {
        href: "/projects?origination=ACCESS",
        label: "ACCESS",
        marker: "marker:text-custos-blue-500",
      },
      {
        href: "/projects?origination=NAIRR",
        label: "NAIRR",
        marker: "marker:text-custos-green-600",
      },
      {
        href: "/projects?origination=internal",
        label: "Internal",
        marker: "marker:text-custos-amber-600",
      },
    ],
  },
  {
    href: "/analytics",
    label: "Analytics",
    icon: ChartColumn,
    group: "allocations",
    connector: "analytics",
  },
  {
    href: "/ssh-access",
    label: "SSH access",
    icon: SquareTerminal,
    group: "access",
    connector: "signer",
  },
  {
    href: "/admin/users",
    label: "Users & Permissions",
    icon: UserCog,
    group: "admin",
    ability: { action: "read", subject: "User" },
  },
  {
    href: "/admin/signer/certificates",
    label: "SSH Certificates",
    icon: KeyRound,
    group: "admin",
    ability: { action: "read", subject: "Signer" },
    connector: "signer",
  },
  {
    href: "/admin/traces",
    label: "Tracing",
    icon: Activity,
    group: "admin",
    ability: { action: "read", subject: "Trace" },
  },
  {
    href: "/admin/events",
    label: "Events",
    icon: Send,
    group: "admin",
    ability: { action: "read", subject: "Trace" },
  },
  {
    href: "/admin/amie",
    label: "AMIE",
    icon: ClipboardList,
    group: "admin",
    ability: { action: "read", subject: "AMIE" },
    connector: "amie-processor",
  },
  {
    href: "/admin/organizations",
    label: "Organizations",
    icon: Building2,
    group: "admin",
    ability: { action: "read", subject: "Organization" },
  },
  {
    href: "/admin/resources",
    label: "Resources",
    icon: HardDrive,
    group: "admin",
    ability: { action: "read", subject: "Cluster" },
  },
  {
    href: "/admin/agreements",
    label: "Agreements",
    icon: ScrollText,
    group: "admin",
    ability: { action: "read", subject: "Agreement" },
  },
  {
    href: "/admin/service-accounts",
    label: "Service accounts",
    icon: Blocks,
    group: "admin",
    ability: { action: "manage", subject: "ServiceAccount" },
  },
];
