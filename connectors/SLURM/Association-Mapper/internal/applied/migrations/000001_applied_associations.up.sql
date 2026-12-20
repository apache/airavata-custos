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

-- What Custos last wrote to each member association, by property. A later write compares SLURM against it to find changes made outside Custos.
-- raised_by names who paused the association's conflict for an admin, a delivery ID or sweep; the next write clears it.
CREATE TABLE IF NOT EXISTS slurm_applied_associations
(
    cluster   VARCHAR(255) NOT NULL,
    account   VARCHAR(255) NOT NULL,
    "user"    VARCHAR(255) NOT NULL,
    state     JSONB        NOT NULL,
    raised_by VARCHAR(255) NOT NULL DEFAULT '',
    PRIMARY KEY (cluster, account, "user")
);
