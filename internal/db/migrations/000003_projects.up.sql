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

CREATE TABLE IF NOT EXISTS projects
(
    id            VARCHAR(255) NOT NULL,
    originated_id VARCHAR(255) NOT NULL,
    title         VARCHAR(255) NOT NULL,
    origination   VARCHAR(255) NOT NULL,
    project_pi_id VARCHAR(255) NOT NULL,
    status        VARCHAR(32)  NOT NULL DEFAULT 'ACTIVE',
    created_time  TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (id),
    CONSTRAINT fk_projects_pi FOREIGN KEY (project_pi_id) REFERENCES users (id) ON DELETE RESTRICT
);
-- Scheduler accounts are lowercase, so IDs that differ only by case would share one.
CREATE UNIQUE INDEX IF NOT EXISTS uq_projects_originated_id ON projects (lower(originated_id));
CREATE INDEX IF NOT EXISTS idx_projects_pi ON projects (project_pi_id);
CREATE INDEX IF NOT EXISTS idx_projects_status ON projects (status);

-- Project-level governance roles (CO_PI / ALLOCATION_MANAGER); the PI is
-- projects.project_pi_id. MEMBER status is derived from
-- compute_allocation_memberships, so it is not stored here. One row per (project, user).
CREATE TABLE IF NOT EXISTS project_memberships
(
    project_id VARCHAR(255) NOT NULL,
    user_id    VARCHAR(255) NOT NULL,
    role       VARCHAR(32)  NOT NULL,
    added_time TIMESTAMPTZ(6) NOT NULL DEFAULT CURRENT_TIMESTAMP(6),
    PRIMARY KEY (project_id, user_id),
    CONSTRAINT fk_project_memberships_project FOREIGN KEY (project_id) REFERENCES projects (id) ON DELETE CASCADE,
    CONSTRAINT fk_project_memberships_user FOREIGN KEY (user_id) REFERENCES users (id) ON DELETE CASCADE,
    CONSTRAINT chk_project_memberships_role CHECK (role IN ('CO_PI', 'ALLOCATION_MANAGER'))
);
CREATE INDEX IF NOT EXISTS idx_project_memberships_role ON project_memberships (role);
