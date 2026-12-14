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

-- GrpTRES limits of one allocation (account association) or member (user association). SU caps (GrpTRESMins) come from core.
CREATE TABLE IF NOT EXISTS slurm_limits
(
    compute_allocation_id            VARCHAR(255) NULL,
    compute_allocation_membership_id VARCHAR(255) NULL,
    tres                             VARCHAR(64)  NOT NULL,
    grp_tres                         BIGINT       NOT NULL,
    CONSTRAINT ck_slurm_limits_scope CHECK (num_nonnulls(compute_allocation_id, compute_allocation_membership_id) = 1),
    CONSTRAINT uq_slurm_limits UNIQUE NULLS NOT DISTINCT (compute_allocation_id, compute_allocation_membership_id, tres),
    CONSTRAINT fk_slurm_limits_allocation FOREIGN KEY (compute_allocation_id) REFERENCES compute_allocations (id) ON DELETE CASCADE,
    CONSTRAINT fk_slurm_limits_membership FOREIGN KEY (compute_allocation_membership_id) REFERENCES compute_allocation_memberships (id) ON DELETE CASCADE
);

-- The QoS names, defined in SLURM, an allocation's account is granted. Its members inherit them.
CREATE TABLE IF NOT EXISTS slurm_qos_grants
(
    compute_allocation_id VARCHAR(255) PRIMARY KEY,
    qos                   TEXT[]       NOT NULL,
    CONSTRAINT fk_slurm_qos_grants_allocation FOREIGN KEY (compute_allocation_id) REFERENCES compute_allocations (id) ON DELETE CASCADE
);

-- The QoS cluster admins defined in SLURM, as the sweep last read them. A grant may name only these.
CREATE TABLE IF NOT EXISTS slurm_qos
(
    compute_cluster_id VARCHAR(255) NOT NULL,
    name               VARCHAR(255) NOT NULL,
    description        TEXT         NOT NULL,
    flags              TEXT[]       NOT NULL,
    max_wall_per_job   BIGINT       NULL,
    refreshed_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (compute_cluster_id, name),
    CONSTRAINT fk_slurm_qos_cluster FOREIGN KEY (compute_cluster_id) REFERENCES compute_clusters (id) ON DELETE CASCADE
);

-- The cluster's partitions, as the sweep last read them.
CREATE TABLE IF NOT EXISTS slurm_partitions
(
    compute_cluster_id VARCHAR(255) NOT NULL,
    name               VARCHAR(255) NOT NULL,
    qos                VARCHAR(255) NOT NULL,
    state              TEXT[]       NOT NULL,
    total_nodes        INTEGER      NOT NULL,
    total_cpus         INTEGER      NOT NULL,
    refreshed_at       TIMESTAMPTZ  NOT NULL DEFAULT NOW(),
    PRIMARY KEY (compute_cluster_id, name),
    CONSTRAINT fk_slurm_partitions_cluster FOREIGN KEY (compute_cluster_id) REFERENCES compute_clusters (id) ON DELETE CASCADE
);

-- What Custos last wrote to each association, by property. A later write compares SLURM against it to find changes made outside Custos. An account association has an empty user.
CREATE TABLE IF NOT EXISTS slurm_applied_associations
(
    cluster VARCHAR(255) NOT NULL,
    account VARCHAR(255) NOT NULL,
    "user"  VARCHAR(255) NOT NULL,
    state   JSONB        NOT NULL,
    PRIMARY KEY (cluster, account, "user")
);
