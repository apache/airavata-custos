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

// Guards MSW fixtures against the schemas they're rendered with.

import allocationsFixture from "@/features/core/allocations/__fixtures__/allocations.json";
import allocationDiffsFixture from "@/features/core/allocations/__fixtures__/diffs.json";
import allocationResourcesFixture from "@/features/core/allocations/__fixtures__/resources.json";
import allocationUsageFixture from "@/features/core/allocations/__fixtures__/usage.json";
import analyticsContextsFixture from "@/features/core/analytics/__fixtures__/contexts.json";
import analyticsJobsFixture from "@/features/core/analytics/__fixtures__/jobs.json";
import analyticsSummariesFixture from "@/features/core/analytics/__fixtures__/usage-summary.json";
import { analyticsContextsSchema } from "@/features/core/analytics/schemas";
import clusterUsersFixture from "@/features/core/clusters/__fixtures__/cluster-users.json";
import clustersFixture from "@/features/core/clusters/__fixtures__/clusters.json";
import settingsFixture from "@/features/core/identity/__fixtures__/settings.json";
import { roleDetailResponseSchema } from "@/features/core/identity/schemas";
import organizationsFixture from "@/features/core/organizations/__fixtures__/organizations.json";
import membersFixture from "@/features/core/projects/__fixtures__/members.json";
import projectsFixture from "@/features/core/projects/__fixtures__/projects.json";
import { projectMemberSchema } from "@/features/core/projects/schemas";
import ratesFixture from "@/features/core/resources/__fixtures__/rates.json";
import resourcesFixture from "@/features/core/resources/__fixtures__/resources.json";
import signerCertificatesFixture from "@/features/core/signer/__fixtures__/certificates.json";
import { certificateSchema } from "@/features/core/signer/schemas";
import { zJob, zUsageSummary } from "@/generated/analytics/zod.gen";
import {
  zComputeAllocationResourceMappingDiff,
  zComputeClusterResource,
  zComputeClusterResourceRate,
  zComputeAllocationStatus,
  zComputeAllocationUsage,
  zComputeCluster,
  zComputeClusterUser,
  zOrganization,
  zProjectResponse,
  zUser,
  zUserIdentity,
  zUserPrivilege,
  zUserRole,
} from "@/generated/core/zod.gen";
import { describe, expect, it } from "vitest";
import { z } from "zod";

describe("MSW fixtures pass current Zod schemas", () => {
  it("project fixtures validate against zProjectResponse", () => {
    const result = z.array(zProjectResponse).safeParse(projectsFixture);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("member fixtures validate against projectMemberSchema", () => {
    const allMembers = Object.values(membersFixture).flat();
    const result = z.array(projectMemberSchema).safeParse(allMembers);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("organization fixtures validate against zOrganization", () => {
    const result = z.array(zOrganization).safeParse(organizationsFixture);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("allocation status fixture values validate against zComputeAllocationStatus", () => {
    const statuses = allocationsFixture.map((a) => a.status);
    const result = z.array(zComputeAllocationStatus).safeParse(statuses);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("allocation resource fixtures validate against zComputeClusterResource", () => {
    const rows = Object.values(allocationResourcesFixture).flat();
    const result = z.array(zComputeClusterResource).safeParse(rows);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("allocation diff fixtures validate against zComputeAllocationResourceMappingDiff", () => {
    const rows = Object.values(allocationDiffsFixture).flat();
    const result = z.array(zComputeAllocationResourceMappingDiff).safeParse(rows);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("allocation usage fixtures validate against zComputeAllocationUsage", () => {
    const rows = Object.values(allocationUsageFixture).flat();
    const result = z.array(zComputeAllocationUsage).safeParse(rows);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("cluster fixtures validate against zComputeCluster", () => {
    const result = z.array(zComputeCluster).safeParse(clustersFixture);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("cluster user fixtures validate against zComputeClusterUser", () => {
    const result = z.array(zComputeClusterUser).safeParse(clusterUsersFixture);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("resource fixtures validate against zComputeClusterResource", () => {
    const result = z.array(zComputeClusterResource).safeParse(resourcesFixture);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("rate fixtures validate against zComputeClusterResourceRate", () => {
    const result = z.array(zComputeClusterResourceRate).safeParse(ratesFixture);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("settings /me user validates against zUser", () => {
    const result = zUser.safeParse(settingsFixture.user);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("settings identity fixtures validate against zUserIdentity", () => {
    const result = z.array(zUserIdentity).safeParse(settingsFixture.identities);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("settings role grants validate against zUserRole", () => {
    const result = z.array(zUserRole).safeParse(settingsFixture.roles);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("settings role details validate against roleDetailResponseSchema", () => {
    const result = z
      .array(roleDetailResponseSchema)
      .safeParse(Object.values(settingsFixture.roleDetails));
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("settings direct grants validate against zUserPrivilege", () => {
    const result = z.array(zUserPrivilege).safeParse(settingsFixture.direct);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("settings role grant ids resolve via roleDetails (internally consistent)", () => {
    const detailIds = Object.keys(settingsFixture.roleDetails);
    for (const grant of settingsFixture.roles) {
      expect(detailIds).toContain(grant.role_id);
    }
  });

  it("analytics contexts fixture validates against analyticsContextsSchema", () => {
    const result = analyticsContextsSchema.safeParse(analyticsContextsFixture);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });

  it("analytics usage-summary fixtures validate against zUsageSummary", () => {
    for (const summary of Object.values(analyticsSummariesFixture)) {
      const result = zUsageSummary.safeParse(summary);
      expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
    }
  });

  it("analytics summary ids resolve to a context allocation (internally consistent)", () => {
    const allocIds = analyticsContextsFixture.flatMap((c) => c.allocations.map((a) => a.id));
    for (const id of Object.keys(analyticsSummariesFixture)) {
      expect(allocIds).toContain(id);
    }
  });

  it("researcher (MEMBER) allocation never carries by_member data", () => {
    const memberProjects = analyticsContextsFixture.filter((c) => c.role === "MEMBER");
    const summaries = new Map(Object.entries(analyticsSummariesFixture));
    for (const c of memberProjects) {
      for (const a of c.allocations) {
        expect(summaries.get(a.id)?.by_member).toBeNull();
      }
    }
  });

  it("analytics jobs fixtures validate against zJob", () => {
    for (const entry of Object.values(analyticsJobsFixture)) {
      const result = z.array(zJob).safeParse(entry.jobs);
      expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
    }
  });
    it("signer certificate fixtures validate against certificateSchema", () => {
    const result = z.array(certificateSchema).safeParse(signerCertificatesFixture);
    expect(result.success, JSON.stringify(result.error?.issues, null, 2)).toBe(true);
  });
});
