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
  zAllocationMembershipResponse,
  zComputeAllocation,
  zComputeAllocationChangeRequest,
  zComputeAllocationChangeRequestInput,
  zComputeAllocationMembershipInput,
  zComputeAllocationMembershipStatus,
  zComputeAllocationStatus,
} from "@/generated/core/zod.gen";
import { z } from "zod";

export const changeRequestStatusSchema = z.enum(["PENDING", "APPROVED", "REJECTED"]);
export type ChangeRequestStatus = z.infer<typeof changeRequestStatusSchema>;

export const allocationMembershipRoleSchema = z.enum([
  "PI",
  "CO_PI",
  "ALLOCATION_MANAGER",
  "MEMBER",
]);
export type AllocationMembershipRole = z.infer<typeof allocationMembershipRoleSchema>;

// The Go role is a string; the portal narrows it to the project roles.
export const allocationMembershipSchema = zAllocationMembershipResponse.extend({
  role: allocationMembershipRoleSchema,
});
export type AllocationMembership = z.infer<typeof allocationMembershipSchema>;

export type MemberStatus = Exclude<AllocationMembership["membership_status"], "DELETED">;

export const isActiveMembership = (m?: Pick<AllocationMembership, "membership_status">) =>
  m?.membership_status === "ACTIVE";

// ChangeStatus is a free-form string on the Go side; we narrow to the documented enum.
export const changeRequestSchema = zComputeAllocationChangeRequest.extend({
  change_status: changeRequestStatusSchema,
});
export type ChangeRequest = z.infer<typeof changeRequestSchema>;

export const createAllocationPayloadSchema = zComputeAllocation
  .pick({
    project_id: true,
    name: true,
    compute_cluster_id: true,
    initial_su_amount: true,
    start_time: true,
    end_time: true,
  })
  .extend({
    project_id: z.string().min(1),
    name: z.string().min(1).max(255),
    compute_cluster_id: z.string().min(1),
    initial_su_amount: z.number().nonnegative(),
    start_time: z.string().min(1),
    end_time: z.string().min(1),
  });
export type CreateAllocationPayload = z.infer<typeof createAllocationPayloadSchema>;

export const createMembershipPayloadSchema = zComputeAllocationMembershipInput.extend({
  compute_allocation_id: z.string().min(1),
  user_id: z.string().min(1),
  start_time: z.string().min(1),
  end_time: z.string().min(1),
  membership_status: zComputeAllocationMembershipStatus.default("ACTIVE"),
});
export type CreateMembershipPayload = z.input<typeof createMembershipPayloadSchema>;

export const createChangeRequestPayloadSchema = zComputeAllocationChangeRequestInput.extend({
  compute_allocation_id: z.string().min(1),
  requested_su_amount: z.number().nonnegative(),
  requested_status: zComputeAllocationStatus,
  reason: z.string().min(1),
  requester_id: z.string().min(1),
});
export type CreateChangeRequestPayload = z.infer<typeof createChangeRequestPayloadSchema>;

export const updateChangeRequestPayloadSchema = zComputeAllocationChangeRequestInput
  .pick({ approver_id: true, reason: true, requested_status: true })
  .extend({
    change_status: changeRequestStatusSchema.optional(),
    requested_su_amount: z.number().nonnegative().optional(),
  })
  .refine((v) => Object.keys(v).length > 0, { message: "patch is empty" });
export type UpdateChangeRequestPayload = z.infer<typeof updateChangeRequestPayloadSchema>;
