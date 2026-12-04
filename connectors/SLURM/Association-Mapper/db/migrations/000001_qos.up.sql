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

-- A SLURM QoS. resource_limits holds ResourceLimit rows; a null count is no limit.
CREATE TABLE IF NOT EXISTS slurm_qos
(
    id                 VARCHAR(255) NOT NULL,
    compute_cluster_id VARCHAR(255) NOT NULL,
    name               VARCHAR(255) NOT NULL,
    description        TEXT         NOT NULL DEFAULT '',
    priority           BIGINT       NOT NULL DEFAULT 0,
    max_wall_minutes_per_job BIGINT     NULL,
    max_jobs_per_user  BIGINT       NULL,
    resource_limits    JSONB        NOT NULL DEFAULT '[]',
    created_at         TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at         TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT uq_slurm_qos_name UNIQUE (name),
    CONSTRAINT fk_slurm_qos_cluster FOREIGN KEY (compute_cluster_id) REFERENCES compute_clusters (id) ON DELETE CASCADE
);

CREATE OR REPLACE TRIGGER trg_slurm_qos_updated_at
    BEFORE UPDATE ON slurm_qos
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- The QoS names an allocation grants its members; the first is the default.
CREATE TABLE IF NOT EXISTS slurm_allocation_qos
(
    compute_allocation_id VARCHAR(255) NOT NULL,
    qos                   TEXT[]       NOT NULL,
    PRIMARY KEY (compute_allocation_id),
    CONSTRAINT fk_slurm_allocation_qos_allocation FOREIGN KEY (compute_allocation_id) REFERENCES compute_allocations (id) ON DELETE CASCADE
);

-- The QoS names replacing the allocation's for one member. A member without a row inherits the allocation's.
CREATE TABLE IF NOT EXISTS slurm_membership_qos
(
    compute_allocation_membership_id VARCHAR(255) NOT NULL,
    qos                              TEXT[]       NOT NULL,
    PRIMARY KEY (compute_allocation_membership_id),
    CONSTRAINT fk_slurm_membership_qos_membership FOREIGN KEY (compute_allocation_membership_id) REFERENCES compute_allocation_memberships (id) ON DELETE CASCADE
);
