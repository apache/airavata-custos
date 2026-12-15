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

import { LastTraceProvider } from "@/features/core/audit/components/LastTraceProvider";
import { SESSION_POLL_SECONDS } from "@/shared/auth/sessionConstants";
import { AbilityProvider } from "@/shared/casl/AbilityProvider";
import { Toaster } from "@/shared/ui/sonner";
import { TooltipProvider } from "@/shared/ui/tooltip";
import { SessionProvider } from "next-auth/react";
import { ThemeProvider } from "next-themes";
import type { ReactNode } from "react";
import { MswProvider } from "./MswProvider";
import { QueryProvider } from "./QueryProvider";

export function Providers({ children }: { children: ReactNode }) {
  return (
    // Only the session request can rewrite the cookie, so it polls to persist refreshed tokens.
    <SessionProvider refetchInterval={SESSION_POLL_SECONDS}>
      <ThemeProvider
        attribute="class"
        defaultTheme="light"
        enableSystem={false}
        storageKey="custos.theme"
        disableTransitionOnChange
      >
        <MswProvider>
          <QueryProvider>
            <AbilityProvider>
              <LastTraceProvider>
                <TooltipProvider>
                  {children}
                  <Toaster position="top-right" richColors />
                </TooltipProvider>
              </LastTraceProvider>
            </AbilityProvider>
          </QueryProvider>
        </MswProvider>
      </ThemeProvider>
    </SessionProvider>
  );
}
