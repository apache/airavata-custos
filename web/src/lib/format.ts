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

// Locale display formats shared across features.

// "Aug 1, 2026"
export function formatDate(value: Date | string): string {
  return new Date(value).toLocaleDateString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
  });
}

// formatDate, or null when iso is absent or not a date.
export function formatOptionalDate(iso?: string): string | null {
  if (!iso || Number.isNaN(new Date(iso).getTime())) return null;
  return formatDate(iso);
}

// "Aug 1, 2026" in the locale's medium date style.
export function formatMediumDate(value: Date | string): string {
  return new Date(value).toLocaleDateString(undefined, { dateStyle: "medium" });
}

export function formatDateTime(iso: string): string {
  return new Date(iso).toLocaleString(undefined, {
    year: "numeric",
    month: "short",
    day: "numeric",
    hour: "2-digit",
    minute: "2-digit",
  });
}

export function formatNumber(n: number): string {
  return new Intl.NumberFormat().format(n);
}

export function pluralize(noun: string, count: number, pluralForm?: string): string {
  if (count === 1) return noun;
  return pluralForm ?? `${noun}s`;
}
