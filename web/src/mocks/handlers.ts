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

import { HttpResponse, http, type RequestHandler } from "msw";
import { agreementsHandlers } from "./handlers/agreements";
import { allocationsHandlers } from "./handlers/allocations";
import { amieHandlers } from "./handlers/amie";
import { analyticsHandlers } from "./handlers/analytics";
import { clustersHandlers } from "./handlers/clusters";
import { eventsHandlers } from "./handlers/events";
import { healthzHandlers } from "./handlers/healthz";
import { identityHandlers } from "./handlers/identity";
import { organizationsHandlers } from "./handlers/organizations";
import { privilegesHandlers } from "./handlers/privileges";
import { projectsHandlers } from "./handlers/projects";
import { resourcesHandlers } from "./handlers/resources";
import { rolesHandlers } from "./handlers/roles";
import { serviceAccountsHandlers } from "./handlers/service-accounts";
import { signerHandlers } from "./handlers/signer";
import { tracesHandlers } from "./handlers/traces";
import { usersHandlers } from "./handlers/users";

export const handlers: RequestHandler[] = [
  ...healthzHandlers,
  http.get("/api/v1/settings", () =>
    HttpResponse.json({
      login_host: "login.example.org",
      connectors: { analytics: {}, "amie-processor": {}, signer: { max_ttl_seconds: 14400 } },
    }),
  ),
  ...privilegesHandlers,
  ...rolesHandlers,
  ...signerHandlers,
  ...identityHandlers,
  ...usersHandlers,
  ...analyticsHandlers,
  ...projectsHandlers,
  ...organizationsHandlers,
  ...allocationsHandlers,
  ...tracesHandlers,
  ...eventsHandlers,
  ...amieHandlers,
  ...clustersHandlers,
  ...resourcesHandlers,
  ...agreementsHandlers,
  ...serviceAccountsHandlers,
];
