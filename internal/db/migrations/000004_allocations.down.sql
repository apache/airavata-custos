-- Licensed to the Apache Software Foundation (ASF) under one
-- or more contributor license agreements.  See the NOTICE file
-- distributed with this work for additional information
-- regarding copyright ownership.  The ASF licenses this file
-- to you under the Apache License, Version 2.0 (the
-- "License"); you may not use this file except in compliance
-- with the License.  You may obtain a copy of the License at
--
--   http://www.apache.org/licenses/LICENSE-2.0
--
-- Unless required by applicable law or agreed to in writing,
-- software distributed under the License is distributed on an
-- "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
-- KIND, either express or implied.  See the License for the
-- specific language governing permissions and limitations
-- under the License.

DROP VIEW IF EXISTS project_roles;
DROP VIEW IF EXISTS compute_allocations_with_period;
DROP VIEW IF EXISTS active_compute_allocation_resource_mappings;
DROP TABLE IF EXISTS compute_allocation_membership_resource_quotas;
DROP TABLE IF EXISTS compute_allocation_usages;
DROP TABLE IF EXISTS compute_allocation_memberships;
DROP TABLE IF EXISTS compute_allocation_resource_mapping_diffs;
DROP TABLE IF EXISTS compute_allocation_change_request_events;
DROP TABLE IF EXISTS compute_allocation_change_requests;
DROP TABLE IF EXISTS compute_cluster_resource_rates;
DROP TABLE IF EXISTS compute_allocation_resource_mappings;
DROP TABLE IF EXISTS compute_cluster_resources;
DROP TABLE IF EXISTS compute_allocations;
