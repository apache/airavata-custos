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

CREATE TABLE IF NOT EXISTS compute_allocations
(
    id                 VARCHAR(255) NOT NULL,
    project_id         VARCHAR(255) NOT NULL,
    name               VARCHAR(255) NOT NULL,
    status             VARCHAR(64)  NOT NULL,
    compute_cluster_id VARCHAR(255) NOT NULL,
    posix_group        VARCHAR(32)  NULL,
    group_provisioned_at TIMESTAMPTZ(6) NULL,
    created_at         TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at         TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT uq_compute_allocations_cluster_posix_group UNIQUE (compute_cluster_id, posix_group),
    CONSTRAINT fk_compute_allocations_project FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE RESTRICT,
    CONSTRAINT fk_compute_allocations_cluster FOREIGN KEY (compute_cluster_id) REFERENCES compute_clusters (id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS idx_compute_allocations_project ON compute_allocations (project_id);
CREATE INDEX IF NOT EXISTS idx_compute_allocations_cluster ON compute_allocations (compute_cluster_id);

CREATE TABLE IF NOT EXISTS compute_cluster_resources
(
    id                 VARCHAR(255) NOT NULL,
    name               VARCHAR(255) NOT NULL,
    resource_type      VARCHAR(64)  NOT NULL,
    compute_cluster_id VARCHAR(255) NOT NULL,
    created_at         TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at         TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT uq_compute_cluster_resources_name UNIQUE (compute_cluster_id, name),
    CONSTRAINT fk_compute_cluster_resources_cluster FOREIGN KEY (compute_cluster_id)
        REFERENCES compute_clusters (id) ON DELETE RESTRICT
);
CREATE INDEX IF NOT EXISTS idx_compute_cluster_resources_type ON compute_cluster_resources (resource_type);
CREATE INDEX IF NOT EXISTS idx_compute_cluster_resources_cluster ON compute_cluster_resources (compute_cluster_id);

CREATE TABLE IF NOT EXISTS compute_allocation_resource_mappings
(
    id                             VARCHAR(255) NOT NULL,
    compute_allocation_id          VARCHAR(255) NOT NULL,
    compute_cluster_resource_id    VARCHAR(255) NOT NULL,
    su_amount                      BIGINT       NOT NULL DEFAULT 0,
    start_time                     TIMESTAMPTZ(6) NOT NULL,
    end_time                       TIMESTAMPTZ(6) NOT NULL,
    created_at                     TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT uq_carm_period UNIQUE (compute_allocation_id, compute_cluster_resource_id, start_time),
    CONSTRAINT fk_carm_allocation FOREIGN KEY (compute_allocation_id)
        REFERENCES compute_allocations (id) ON DELETE CASCADE,
    CONSTRAINT fk_carm_resource FOREIGN KEY (compute_cluster_resource_id)
        REFERENCES compute_cluster_resources (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_carm_allocation ON compute_allocation_resource_mappings (compute_allocation_id);
CREATE INDEX IF NOT EXISTS idx_carm_resource ON compute_allocation_resource_mappings (compute_cluster_resource_id);

-- A mapping is active from its start through its (inclusive) end date.
CREATE OR REPLACE VIEW active_compute_allocation_resource_mappings AS
SELECT * FROM compute_allocation_resource_mappings WHERE start_time <= now() AND now() < end_time + INTERVAL '1 day';

-- An allocation's SUs are its active mappings' sum, and its period their span: 0 and null while none is active.
CREATE OR REPLACE VIEW compute_allocations_with_period AS
SELECT a.*,
       (SELECT COALESCE(SUM(m.su_amount), 0)::BIGINT FROM active_compute_allocation_resource_mappings m WHERE m.compute_allocation_id = a.id) AS su_amount,
       (SELECT MIN(m.start_time) FROM active_compute_allocation_resource_mappings m WHERE m.compute_allocation_id = a.id) AS start_time,
       (SELECT MAX(m.end_time) FROM active_compute_allocation_resource_mappings m WHERE m.compute_allocation_id = a.id) AS end_time
  FROM compute_allocations a;

CREATE TABLE IF NOT EXISTS compute_cluster_resource_rates
(
    id                             VARCHAR(255) NOT NULL,
    compute_cluster_resource_id    VARCHAR(255) NOT NULL,
    rate                           DOUBLE PRECISION       NOT NULL DEFAULT 0,
    start_time                     TIMESTAMPTZ(6) NOT NULL,
    end_time                       TIMESTAMPTZ(6) NOT NULL,
    created_at                     TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at                     TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT fk_carr_rates_resource FOREIGN KEY (compute_cluster_resource_id)
        REFERENCES compute_cluster_resources (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_carr_rates_resource ON compute_cluster_resource_rates (compute_cluster_resource_id);
CREATE INDEX IF NOT EXISTS idx_carr_rates_window ON compute_cluster_resource_rates (compute_cluster_resource_id, start_time, end_time);

-- Each mapping change. Per mapping, SUM(su_amount_delta) is su_amount, and 'epoch' + SUM(start_time_delta) and
-- 'epoch' + SUM(end_time_delta) are its dates; date deltas hold no day or month parts, so the sums ignore time zones.
CREATE TABLE IF NOT EXISTS compute_allocation_resource_mapping_diffs
(
    id                                     VARCHAR(255) NOT NULL,
    compute_allocation_resource_mapping_id VARCHAR(255) NOT NULL,
    diff_type                              VARCHAR(64)  NOT NULL,
    su_amount_delta                        BIGINT       NOT NULL DEFAULT 0,
    start_time_delta                       INTERVAL     NOT NULL DEFAULT '0',
    end_time_delta                         INTERVAL     NOT NULL DEFAULT '0',
    created_at                             TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT fk_carmd_mapping FOREIGN KEY (compute_allocation_resource_mapping_id)
        REFERENCES compute_allocation_resource_mappings (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_carmd_mapping ON compute_allocation_resource_mapping_diffs (compute_allocation_resource_mapping_id, created_at);

CREATE TABLE IF NOT EXISTS compute_allocation_change_requests
(
    id                    VARCHAR(255) NOT NULL,
    compute_allocation_id VARCHAR(255) NOT NULL,
    requested_su_amount   DOUBLE PRECISION NOT NULL DEFAULT 0,
    requested_status      VARCHAR(64)  NOT NULL,
    reason                TEXT         NOT NULL,
    change_status         VARCHAR(64)  NOT NULL,
    requester_id          VARCHAR(255) NOT NULL,
    approver_id           VARCHAR(255) NOT NULL DEFAULT '',
    timestamp             TIMESTAMPTZ(6) NOT NULL,
    created_at            TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT fk_compute_allocation_change_requests_allocation FOREIGN KEY (compute_allocation_id)
        REFERENCES compute_allocations (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_change_requests_allocation ON compute_allocation_change_requests (compute_allocation_id, timestamp);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_change_requests_status ON compute_allocation_change_requests (change_status);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_change_requests_requester ON compute_allocation_change_requests (requester_id);

CREATE TABLE IF NOT EXISTS compute_allocation_change_request_events
(
    id                                   VARCHAR(255) NOT NULL,
    compute_allocation_change_request_id VARCHAR(255) NOT NULL,
    event_type                           VARCHAR(64)  NOT NULL,
    description                          TEXT         NOT NULL,
    timestamp                            TIMESTAMPTZ(6) NOT NULL,
    created_at                           TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id)
);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_change_request_events_request ON compute_allocation_change_request_events (compute_allocation_change_request_id, timestamp);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_change_request_events_type ON compute_allocation_change_request_events (event_type);

CREATE TABLE IF NOT EXISTS compute_allocation_memberships
(
    id                    VARCHAR(255) NOT NULL,
    compute_allocation_id VARCHAR(255) NOT NULL,
    user_id               VARCHAR(255) NOT NULL,
    start_time            TIMESTAMPTZ(6) NOT NULL,
    end_time              TIMESTAMPTZ(6) NOT NULL,
    membership_status     VARCHAR(64)  NOT NULL,
    created_at            TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT uq_compute_allocation_memberships_allocation_user UNIQUE (compute_allocation_id, user_id),
    CONSTRAINT fk_compute_allocation_memberships_allocation FOREIGN KEY (compute_allocation_id)
        REFERENCES compute_allocations (id) ON DELETE CASCADE,
    CONSTRAINT fk_compute_allocation_memberships_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_memberships_user ON compute_allocation_memberships (user_id);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_memberships_status ON compute_allocation_memberships (membership_status);

CREATE TABLE IF NOT EXISTS compute_allocation_usages
(
    id                             VARCHAR(255) NOT NULL,
    compute_allocation_id          VARCHAR(255) NOT NULL,
    used_raw_amount                DOUBLE PRECISION       NOT NULL DEFAULT 0,
    used_su_amount                 DOUBLE PRECISION       NOT NULL DEFAULT 0,
    calculated_time                TIMESTAMPTZ(6) NOT NULL,
    user_id                        VARCHAR(255) NOT NULL DEFAULT '',
    job_id                         VARCHAR(255) NOT NULL DEFAULT '',
    compute_cluster_resource_id    VARCHAR(255) NOT NULL DEFAULT '',
    created_at                     TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id)
);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_usages_allocation ON compute_allocation_usages (compute_allocation_id, calculated_time);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_usages_user ON compute_allocation_usages (user_id);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_usages_job ON compute_allocation_usages (job_id);
CREATE INDEX IF NOT EXISTS idx_compute_allocation_usages_resource ON compute_allocation_usages (compute_cluster_resource_id);

CREATE TABLE IF NOT EXISTS compute_allocation_membership_resource_quotas
(
    id                               VARCHAR(255) NOT NULL,
    compute_allocation_membership_id VARCHAR(255) NOT NULL,
    compute_cluster_resource_id      VARCHAR(255) NOT NULL,
    su_amount                        BIGINT       NOT NULL DEFAULT 0,
    created_at                       TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    updated_at                       TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT uq_camrq_membership_resource UNIQUE (compute_allocation_membership_id, compute_cluster_resource_id),
    CONSTRAINT fk_camrq_membership FOREIGN KEY (compute_allocation_membership_id)
        REFERENCES compute_allocation_memberships (id) ON DELETE CASCADE,
    CONSTRAINT fk_camrq_resource FOREIGN KEY (compute_cluster_resource_id)
        REFERENCES compute_cluster_resources (id) ON DELETE CASCADE
);
CREATE INDEX IF NOT EXISTS idx_camrq_resource ON compute_allocation_membership_resource_quotas (compute_cluster_resource_id);

CREATE OR REPLACE TRIGGER trg_compute_allocations_updated_at
    BEFORE UPDATE ON compute_allocations
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE OR REPLACE TRIGGER trg_compute_cluster_resources_updated_at
    BEFORE UPDATE ON compute_cluster_resources
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE OR REPLACE TRIGGER trg_compute_cluster_resource_rates_updated_at
    BEFORE UPDATE ON compute_cluster_resource_rates
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

CREATE OR REPLACE TRIGGER trg_compute_allocation_membership_resource_quotas_updated_at
    BEFORE UPDATE ON compute_allocation_membership_resource_quotas
    FOR EACH ROW EXECUTE FUNCTION set_updated_at();

-- One row per role: the PI and tags are project-wide (compute_allocation_id
-- NULL, covering every allocation of the project); active members hold MEMBER on
-- their own allocation.
CREATE OR REPLACE VIEW project_roles AS
SELECT id AS project_id, project_pi_id AS user_id, 'PI' AS role, NULL AS compute_allocation_id, created_time AS added_time
  FROM projects
UNION ALL
SELECT project_id, user_id, role, NULL, added_time
  FROM project_memberships
UNION ALL
SELECT ca.project_id, cam.user_id, 'MEMBER', cam.compute_allocation_id, cam.start_time
  FROM compute_allocation_memberships cam
  JOIN compute_allocations ca ON ca.id = cam.compute_allocation_id
 WHERE cam.membership_status = 'ACTIVE';
