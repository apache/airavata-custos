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

// Test-only: mints a NextAuth session cookie so e2e tests skip the OIDC
// handshake. The app has no auth bypass; real OIDC runs in playwright.live.

import type { Page } from "@playwright/test";
import { encode } from "next-auth/jwt";

// researcher - no privileges, sees only their own allocations and projects
// readOnlyAdmin - reads users, organizations, clusters and allocations
// manager - reads and writes allocations and projects, reads the rest and AMIE
// admin - reads and writes everything, manages roles and privileges
export type Persona =   | "researcher" | "readOnlyAdmin" | "manager" | "signer-reader" | "admin";

// Real privilege keys so browser abilities (PRIVILEGE_ABILITY_MAP) and the nav
// gates resolve per persona. The MSW /me/privileges handler reads the
// matching test-privileges cookie set below.
const PRIVILEGES: Record<Persona, string[]> = {
  researcher: [],
  readOnlyAdmin: [
    "core:users:read",
    "core:organizations:read",
    "core:clusters:read",
    "core:cluster-resources:read",
    "core:allocations:read",
  ],
  manager: [
    "core:allocations:read",
    "core:allocations:write",
    "core:projects:read",
    "core:projects:write",
    "core:clusters:read",
    "core:cluster-resources:read",
    "core:users:read",
    "core:organizations:read",
    "amie:packets:read",
    "amie:replies:read",
  ],
  admin: [
    "core:clusters:read",
    "core:clusters:write",
    "core:cluster-resources:read",
    "core:cluster-resources:write",
    "core:allocations:read",
    "core:allocations:write",
    "core:projects:read",
    "core:projects:write",
    "core:users:read",
    "core:users:write",
    "core:organizations:read",
    "core:organizations:write",
    "core:traces:read",
    "core:events:manage",
    "core:privileges:grant",
    "core:roles:manage",
    "core:agreements:read",
    "core:agreements:manage",
    "core:service-accounts:manage",
    "amie:packets:read",
    "amie:packets:write",
    "amie:replies:read",
    "amie:replies:write",
    "amie:unmapped:read",
    "amie:unmapped:write",
    "signer:certificates:read",
    "signer:certificates:write",
  ],
  "signer-reader": ["signer:certificates:read"],
};

const NAMES: Record<Persona, string> = {
  researcher: "Test Researcher",
  readOnlyAdmin: "Test Read-only Admin",
  manager: "Test Manager",
  admin: "Test Admin",
  "signer-reader": "Test Signer Reader",
};

export async function signInAs(
  page: Page,
  persona: Persona = "admin",
  gate?: "onboarding" | "consent",
) {
  const secret = process.env.NEXTAUTH_SECRET;
  if (!secret) {
    throw new Error("NEXTAUTH_SECRET must be set for the cookie-injection fixture");
  }

  const token = await encode({
    salt: "custos.session-token",
    secret,
    token: {
      sub: `test-${persona}`,
      custosUserId: `test-${persona}`,
      name: NAMES[persona],
      email: `${persona}@custos.local`,
      privileges: PRIVILEGES[persona],
      accessToken: "test-mock-bearer",
      needsOnboarding: gate === "onboarding",
      consentPending: gate === "consent",
    },
  });

  const port = process.env.PORT ?? "3217";
  const url = `http://localhost:${port}`;
  await page.context().addCookies([
    {
      name: "custos.session-token",
      value: token,
      url,
      httpOnly: true,
      secure: false,
      sameSite: "Lax",
    },
    // Non-httpOnly so the browser-context MSW /me/privileges handler can read
    // it and scope abilities to this persona.
    {
      name: "custos.test-privileges",
      value: PRIVILEGES[persona].join(","),
      url,
      httpOnly: false,
      secure: false,
      sameSite: "Lax",
    },
    // Read by the MSW /me handler to return the pending agreement for the gate.
    ...(gate
      ? [{ name: "custos.test-gate", value: gate, url, httpOnly: false, secure: false, sameSite: "Lax" as const }]
      : []),
  ]);
}
