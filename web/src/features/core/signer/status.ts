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

import { formatDate, pluralize } from "@/lib/format";
import { DAY_SECONDS, HOUR_SECONDS, MINUTE_SECONDS } from "@/lib/time";
import type { StatusBadgeVariant } from "@/shared/ui/StatusBadge";
import type { Certificate } from "./schemas";

const LIFETIME_PRESETS = [
  HOUR_SECONDS,
  2 * HOUR_SECONDS,
  4 * HOUR_SECONDS,
  DAY_SECONDS,
  7 * DAY_SECONDS,
  30 * DAY_SECONDS,
];
export const DEFAULT_SSH_PORT = 22;
const USER_ACTOR_PREFIX = "user/";

export type CertificateStatus = "active" | "not-yet-valid" | "expired" | "revoked";

export function userIdOf(actor: string | undefined): string | null {
  return actor?.startsWith(USER_ACTOR_PREFIX) ? actor.slice(USER_ACTOR_PREFIX.length) : null;
}

export const CERTIFICATE_STATUS_LABELS: Record<CertificateStatus, string> = {
  active: "Active",
  "not-yet-valid": "Not yet valid",
  expired: "Expired",
  revoked: "Revoked",
};

// Revocation takes precedence over time-based validity.
export function getCertificateStatus(cert: Certificate, now: Date = new Date()): CertificateStatus {
  if (cert.revoked) return "revoked";
  const nowSeconds = Math.floor(now.getTime() / 1000);
  if (cert.valid_after > nowSeconds) return "not-yet-valid";
  if (cert.valid_before <= nowSeconds) return "expired";
  return "active";
}

export function statusBadgeVariantFromCertificateStatus(
  status: CertificateStatus,
): StatusBadgeVariant {
  if (status === "active") return "active";
  if (status === "expired") return "expired";
  if (status === "not-yet-valid") return "pending";
  return "deleted";
}

export function formatUnixSeconds(seconds: number): string {
  return new Date(seconds * 1000).toLocaleString();
}

export function formatUnixDate(seconds: number): string {
  return formatDate(new Date(seconds * 1000));
}

// Time left on an active certificate, otherwise its end date. Certificates last at most a day.
export function formatValidUntil(cert: Certificate, now: Date = new Date()): string {
  if (getCertificateStatus(cert, now) !== "active") return formatUnixDate(cert.valid_before);
  const secondsLeft = cert.valid_before - Math.floor(now.getTime() / 1000);
  if (secondsLeft < MINUTE_SECONDS) return "in less than a minute";
  if (secondsLeft < HOUR_SECONDS) return `in ${Math.floor(secondsLeft / MINUTE_SECONDS)} min`;
  const hours = Math.floor(secondsLeft / HOUR_SECONDS);
  return `in ${hours}h ${Math.floor((secondsLeft % HOUR_SECONDS) / MINUTE_SECONDS)}m`;
}

// The standard options a certificate can carry, in display order.
export const CERTIFICATE_OPTIONS: Array<{ name: string; label: string }> = [
  { name: "permit-pty", label: "Terminal sessions" },
  { name: "permit-port-forwarding", label: "Port forwarding" },
  { name: "permit-agent-forwarding", label: "Agent forwarding" },
  { name: "permit-X11-forwarding", label: "Graphical apps (X11)" },
  { name: "permit-user-rc", label: "Run ~/.ssh/rc at login" },
];

// The preset lifetimes shorter than the longest the site allows, then the longest.
export function lifetimeChoices(longest: number): Array<{ seconds: number; label: string }> {
  const seconds = [...LIFETIME_PRESETS.filter((s) => s < longest), longest];
  return seconds.map((s) => ({ seconds: s, label: formatLifetime(s) }));
}

export function sshLoginCommand(principal: string, host: string, port: number): string {
  return `ssh ${port === DEFAULT_SSH_PORT ? "" : `-p ${port} `}${principal}@${host}`;
}

export function formatCertificateLifetime(cert: Certificate): string {
  return formatLifetime(Math.max(0, cert.valid_before - cert.valid_after));
}

function formatLifetime(seconds: number): string {
  const days = seconds / DAY_SECONDS;
  if (Number.isInteger(days) && days > 0) return `${days} ${pluralize("day", days)}`;
  const hours = Math.floor(seconds / HOUR_SECONDS);
  const minutes = Math.floor((seconds % HOUR_SECONDS) / MINUTE_SECONDS);
  if (hours > 0 && minutes === 0) return `${hours} ${pluralize("hour", hours)}`;
  if (hours > 0) return `${hours}h ${minutes}m`;
  if (minutes > 0) return `${minutes} ${pluralize("minute", minutes)}`;
  return `${seconds} seconds`;
}
