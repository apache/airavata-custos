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

import { cn } from "@/lib/utils";
import * as React from "react";

export type UsageBarProps = {
  value: number;
  max: number;
  label?: React.ReactNode;
  ariaLabel?: string;
  className?: string;
  size?: "sm" | "md";
};

function thresholdColor(ratio: number): string {
  // 100%+ flips to green per Figma — full bars read "done", not "danger".
  if (ratio >= 1) return "bg-[color:var(--custos-green-500)]";
  if (ratio >= 0.9) return "bg-[color:var(--custos-red-500)]";
  if (ratio >= 0.75) return "bg-[color:var(--custos-amber-500)]";
  return "bg-brand";
}

export function UsageBar({ value, max, label, ariaLabel, className, size = "md" }: UsageBarProps) {
  const safeMax = max <= 0 ? 1 : max;
  const ratio = Math.min(1, Math.max(0, value / safeMax));
  const pct = Math.round(ratio * 1000) / 10;
  const heightClass = size === "sm" ? "h-1.5" : "h-2.5";
  return (
    <div className={cn("w-full", className)}>
      {label ? (
        <div className="mb-1 flex items-baseline justify-between text-xs text-muted-foreground">
          <span>{label}</span>
          <span>{pct.toFixed(1)}%</span>
        </div>
      ) : null}
      <div
        role="progressbar"
        aria-label={ariaLabel ?? (typeof label === "string" ? label : "Usage")}
        aria-valuenow={value}
        aria-valuemin={0}
        aria-valuemax={max}
        tabIndex={0}
        className={cn("w-full overflow-hidden rounded-full bg-muted", heightClass)}
      >
        <div
          className={cn("h-full rounded-full transition-all", thresholdColor(ratio))}
          style={{ width: `${pct}%` }}
        />
      </div>
    </div>
  );
}
