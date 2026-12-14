-- Licensed to the Apache Software Foundation (ASF) under one or more
-- contributor license agreements. See the NOTICE file distributed with this
-- work for additional information regarding copyright ownership. Licensed
-- under the Apache License, Version 2.0.
--
-- Dev-only seed: populates rows the AMIE protocol does not produce
-- (resources, rates, mappings, usages, change requests, quota). Apply
-- AFTER the AMIE baseline scenario has run so the referenced cluster +
-- allocation UUIDs exist. Safe to re-apply (idempotent).


-- ---------------------------------------------------------------------------
-- Resources (cluster-scoped resource catalog)
-- ---------------------------------------------------------------------------
SET TIME ZONE 'UTC';

INSERT INTO compute_cluster_resources (id, name, resource_type, compute_cluster_id)
SELECT 'res-cpu', 'CPU Service Units', 'slurm', id
FROM compute_clusters
WHERE id = '00000000-0000-0000-0000-000000000001'
ON CONFLICT DO NOTHING;

INSERT INTO compute_cluster_resources (id, name, resource_type, compute_cluster_id)
SELECT 'res-gpu', 'GPU Service Units', 'slurm', id
FROM compute_clusters
WHERE id = '00000000-0000-0000-0000-000000000001'
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- Resource → Allocation mappings (one CPU mapping per baseline allocation,
-- and one GPU mapping on BL-001 so the UI shows multi-resource state). They date
-- their allocations for the rates' year.
-- ---------------------------------------------------------------------------
INSERT INTO compute_allocation_resource_mappings (id, compute_allocation_id, compute_cluster_resource_id,
                                                  su_amount, start_time, end_time)
SELECT CONCAT('arm-cpu-', SUBSTRING(ca.id, 1, 8)), ca.id, 'res-cpu', 10000, '2026-01-01 00:00:00', '2027-12-31 00:00:00'
FROM compute_allocations ca
WHERE ca.compute_cluster_id = '00000000-0000-0000-0000-000000000001'
ON CONFLICT DO NOTHING;

INSERT INTO compute_allocation_resource_mappings (id, compute_allocation_id, compute_cluster_resource_id,
                                                  su_amount, start_time, end_time)
SELECT CONCAT('arm-gpu-', SUBSTRING(ca.id, 1, 8)), ca.id, 'res-gpu', 200, '2026-01-01 00:00:00', '2027-12-31 00:00:00'
FROM compute_allocations ca
         JOIN projects p ON p.id = ca.project_id
WHERE p.title = 'Baseline Project 1'
   OR p.originated_id = 'BL-001'
ON CONFLICT DO NOTHING;

-- A mapping's diffs open with its seeded SUs, and its dates as deltas from the epoch.
INSERT INTO compute_allocation_resource_mapping_diffs
    (id, compute_allocation_resource_mapping_id, diff_type, su_amount_delta, start_time_delta, end_time_delta)
SELECT gen_random_uuid()::text, m.id, 'NEW', m.su_amount,
       make_interval(secs => EXTRACT(EPOCH FROM m.start_time)), make_interval(secs => EXTRACT(EPOCH FROM m.end_time))
FROM compute_allocation_resource_mappings m
WHERE NOT EXISTS (SELECT 1 FROM compute_allocation_resource_mapping_diffs d WHERE d.compute_allocation_resource_mapping_id = m.id);

-- ---------------------------------------------------------------------------
-- Resource rates
-- ---------------------------------------------------------------------------
INSERT INTO compute_cluster_resource_rates (id, compute_cluster_resource_id, rate, start_time, end_time)
VALUES ('rate-cpu', 'res-cpu', 1.0, '2026-01-01 00:00:00', '2027-12-31 00:00:00'),
       ('rate-gpu', 'res-gpu', 10.0, '2026-01-01 00:00:00', '2027-12-31 00:00:00')
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- Usage record (one sample job per baseline allocation)
-- ---------------------------------------------------------------------------
INSERT INTO compute_allocation_usages
(id, compute_allocation_id, used_raw_amount, used_su_amount, calculated_time, user_id, job_id,
 compute_cluster_resource_id)
SELECT CONCAT('usage-', SUBSTRING(ca.id, 1, 8)),
       ca.id,
       250,
       250,
       '2026-06-10 12:00:00',
       u.id,
       CONCAT('job-', SUBSTRING(ca.id, 1, 8)),
       'res-cpu'
FROM compute_allocations ca
         JOIN compute_cluster_users ccu ON ccu.compute_cluster_id = ca.compute_cluster_id
         JOIN users u ON u.id = ccu.user_id
WHERE ca.compute_cluster_id = '00000000-0000-0000-0000-000000000001'
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- Change request + event (one PENDING request on the supplemented allocation)
-- ---------------------------------------------------------------------------
INSERT INTO compute_allocation_change_requests
(id, compute_allocation_id, requested_su_amount, requested_status, reason, change_status, requester_id, approver_id,
 timestamp)
SELECT 'chreq-bl001',
       ca.id,
       25000,
       'ACTIVE',
       'Additional SUs for end-of-year run',
       'PENDING',
       'dev-researcher',
       '',
       '2026-06-12 09:00:00'
FROM compute_allocations ca
         JOIN projects p ON p.id = ca.project_id
WHERE p.title = 'Baseline Project 1'
   OR p.originated_id = 'BL-001' LIMIT 1
ON CONFLICT DO NOTHING;

INSERT INTO compute_allocation_change_request_events
(id, compute_allocation_change_request_id, event_type, description, timestamp)
VALUES ('chreq-bl001-e1', 'chreq-bl001', 'CREATED', 'Change request submitted by researcher.', '2026-06-12 09:00:00'),
       ('chreq-bl001-e2', 'chreq-bl001', 'COMMENTED', 'PI reviewed and queued for approval.',
        '2026-06-13 11:30:00')
ON CONFLICT DO NOTHING;

-- ---------------------------------------------------------------------------
-- Membership quota (one example: cap a member's GPU resource amount)
-- ---------------------------------------------------------------------------
INSERT INTO compute_allocation_membership_resource_quotas
(id, compute_allocation_membership_id, compute_cluster_resource_id, su_amount)
SELECT CONCAT('quota-', SUBSTRING(m.id, 1, 8)), m.id, 'res-gpu', 50
FROM compute_allocation_memberships m
         JOIN compute_allocations ca ON ca.id = m.compute_allocation_id
         JOIN projects p ON p.id = ca.project_id
WHERE p.title = 'Baseline Project 1'
   OR p.originated_id = 'BL-001' LIMIT 1
ON CONFLICT DO NOTHING;
