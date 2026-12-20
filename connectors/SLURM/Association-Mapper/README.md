<!--
    Licensed to the Apache Software Foundation (ASF) under one
    or more contributor license agreements.  See the NOTICE file
    distributed with this work for additional information
    regarding copyright ownership.  The ASF licenses this file
    to you under the Apache License, Version 2.0 (the
    "License"); you may not use this file except in compliance
    with the License.  You may obtain a copy of the License at

      http://www.apache.org/licenses/LICENSE-2.0

    Unless required by applicable law or agreed to in writing,
    software distributed under the License is distributed on an
    "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
    KIND, either express or implied.  See the License for the
    specific language governing permissions and limitations
    under the License.
-->

# SLURM Association-Mapper

The SLURM Association-Mapper turns Custos allocations into SLURM accounts and associations through `slurmrestd`. Each
allocation becomes an account, and each active member gets an association on it to charge jobs. Removed or inactive
members lose theirs. Enable it on a SLURM cluster whose accounts Custos manages.

## How it works

Events apply each change as it happens. A periodic sweep applies any change an event missed or applied too early.

| Event | Action |
|---|---|
| `compute_allocation::create` | Create the SLURM account, named after the project's `originated_id` in lowercase, under its organization |
| `compute_allocation::update` | When the allocation becomes `ACTIVE`, cap the account's `GrpTRESMins` on `billing` at its SUs, write its child accounts and their caps, and its members' associations. When it leaves `ACTIVE`, remove the associations |
| `compute_allocation::delete` | Remove all members' associations. The account stays, so its job history remains attributable. |
| `compute_allocation_resource_mapping::create`, `::update` | Create the resource's child account, `<originated_id>+<resource>`, under the allocation's account, and cap it at the mapping's SUs. Skipped until the allocation is `ACTIVE` |
| `compute_allocation_resource_mapping::delete` | Remove the child account's member associations |
| `compute_allocation_membership::create` | Write the member's association |
| `compute_allocation_membership::update` | Remove the association when the membership leaves `ACTIVE`, write it again when it returns |
| `compute_allocation_membership::delete` | Remove the member's association on that allocation only |
| `compute_cluster_user::provision` | Write the associations of the user's memberships that were waiting for the account |
| `compute_allocation_membership_resource_quota::create`, `::update`, `::delete` | Rewrite the member's associations from all of their quotas |

A member without quotas gets one association on the allocation's account, with no QoS, partition or cap, so they draw
on its pool wherever the cluster lets them run. A quota on a resource instead puts the member on its child account,
in its partition and capped at the quota. Such a member leaves the allocation's pool. A child account's usage also
counts against the allocation's cap.

A mapping or quota with no SUs set (`NULL`) is uncapped, and one at 0 SUs blocks jobs there. An allocation with no SUs
is uncapped.

While another allocation of the project is active on the cluster, and so on the same account, an allocation that ends or
is deleted changes nothing in SLURM. The sweep does the removals.

A renewal uses the same accounts, and SLURM keeps counting what was used on them before. So each SU cap is the active
allocation's plus the billing recorded under the project's other allocations on the cluster, by resource for a child
account and by member for a quota. This needs `PriorityDecayHalfLife=0` in `slurm.conf`; otherwise SLURM forgets past
usage over time and the caps become too high.

- The earlier allocation's jobs recorded after the handover count against the account's new cap until the cap is next written.
- Deleting an allocation or merging users drops usage records SLURM still counts, so later caps are too low by that much.
- Usage records do not say which account a job used, so a child account's or quota's cap is too high by what was used
  earlier on the allocation's own account. That account's cap still holds.
- SLURM resets a member's usage when their association is removed, so after a gap or a merge a member's cap can be too
  high. The account's cap still holds.

Before writing an association, the connector makes `none` the user's default account. `none` runs no jobs, so each job
must name the allocation it charges.

A membership write checks the member's associations first. One in another partition than Custos writes there, none on
the allocation's account and the resource's on a child account, is a conflict: the event fails, changes nothing, and
names what it found in the audit row. Resolve a conflict on the cluster, then retry the failed event. A removal checks
nothing and also removes partition associations.
The sweep treats every account nested under an allocation's account as its child account.

An association needs the member's cluster account on the cluster. The membership event writes it only if the account is
already provisioned, such as by the COmanage Identity-Provisioner. Otherwise the provision event does. An account never
marked provisioned gets no association.

The sweep waits `association_provision_grace` after provisioning, until the account reaches the directory and the name
cache. An association written earlier makes `slurmctld` cache a failed uid lookup and reject the user's jobs.
The provision event waits the same.

The sweep runs at startup, then every `core.reconcile_interval`. Per cluster, it compares SLURM's associations
with those the allocations call for. It writes what is missing or differs, except for limits changed in SLURM, which wait
for an admin as a [conflict](#conflicts), and removes stale member associations. It
skips associations on accounts Custos does not manage and the account-level records that carry an allocation's limits.
It skips a cluster whose associations it cannot read.
It leaves an active member's associations in an account as they are, and logs a warning, if any of them is a conflict.
An empty desired set usually means a failed lookup, so the sweep removes nothing and logs a warning.

## Configuration

Settings are in the `connectors.slurm-mapper` block of [`config/custos.yaml`](../../../config/custos.yaml).

| YAML key | Variable | Purpose |
|---|---|---|
| `slurm_api.url` | `SLURM_API_URL` | `slurmrestd` base URL, such as `https://slurm.example.org:6820` |
| `slurm_api.username` | `SLURM_API_USERNAME` | SLURM user, sent as `X-SLURM-USER-NAME` |
| `slurm_api.token` | `SLURM_TOKEN` | JWT for that user, sent as `X-SLURM-USER-TOKEN` |
| `slurm_api.version` | `SLURM_API_VERSION` | Minor version only, such as `40` for `v0.0.40`. `slurmrestd -d list` shows supported versions. |
| `association_provision_grace` | | How long the sweep holds back a just-provisioned account, sample `30s` |
| `slurm_api.request_timeout` | | Deadline for one slurmrestd request, sample `30s` |

The sample reads each value from the variable in the second column. If any `slurm_api` setting is
empty, the connector skips loading. It logs
`SLURM API credentials not fully provided, skipping SLURM Association Mapper connector` and reports the gap on
`GET /connectors`. A missing or non-positive duration skips it the same way.

Check the endpoint and token with a ping:

```bash
export SLURM_API='https://slurm.example.org:6820'
export SLURM_USER='slurm'
export SLURM_TOKEN="$(scontrol token lifespan=3600 | awk -F= '{print $2}')"
export SLURM_API_VERSION='40'

curl -sS \
  -H "X-SLURM-USER-NAME: $SLURM_USER" \
  -H "X-SLURM-USER-TOKEN: $SLURM_TOKEN" \
  "$SLURM_API/slurm/v0.0.$SLURM_API_VERSION/ping" | jq
```

## Conflicts

A member association's `GrpTRES` or `GrpTRESMins` limit that SLURM changed since Custos last wrote it is a conflict. The connector keeps what
it last wrote to each member association in its own `slurm_applied_associations` table, migrated on load. A conflict pauses the
event's delivery with its diffs, shown under Events, Workflows. Custos wins writes Custos's values over SLURM; Endpoint
wins is refused, as Custos keeps no limit it could take from SLURM. The sweep leaves a conflicting member association
alone and publishes `slurm_association::conflict` for it once, until the next write; that event's delivery rewrites the
member's association as `compute_allocation_membership::update` does, and pauses the same way. One conflict pauses one
delivery; any other event on that association leaves its write to that delivery.

## Operations

The event handlers write audit rows with `source=slurm`. The sweep writes none.

| Entity | Event types |
|---|---|
| `compute_allocation` | `ComputeAllocationCreationSucceeded`, `ComputeAllocationCreationFailed`, `ComputeAllocationProvisioned`, `ComputeAllocationDeprovisioned`, `ComputeAllocationUpdateFailed`, `ComputeAllocationDeletionFailed` |
| `compute_allocation_resource_mapping` | `ComputeAllocationResourceMappingCreationSucceeded`, `ComputeAllocationResourceMappingCreationFailed`, `ComputeAllocationResourceMappingUpdateSucceeded`, `ComputeAllocationResourceMappingUpdateFailed`, `ComputeAllocationResourceMappingDeletionSucceeded`, `ComputeAllocationResourceMappingDeletionFailed` |
| `compute_allocation_membership` | `ComputeAllocationMembershipCreationSucceeded`, `ComputeAllocationMembershipCreationFailed`, `ComputeAllocationMembershipDeprovisioned`, `ComputeAllocationMembershipUpdateSucceeded`, `ComputeAllocationMembershipUpdateFailed`, `ComputeAllocationMembershipDeletionFailed` |
| `compute_allocation_membership_resource_quota` | `ComputeAllocationMembershipResourceQuotaCreationSucceeded`, `ComputeAllocationMembershipResourceQuotaCreationFailed`, `ComputeAllocationMembershipResourceQuotaUpdateSucceeded`, `ComputeAllocationMembershipResourceQuotaUpdateFailed`, `ComputeAllocationMembershipResourceQuotaDeletionSucceeded`, `ComputeAllocationMembershipResourceQuotaDeletionFailed` |
| `compute_cluster_user` | `ComputeClusterUserProvisioned`, `ComputeClusterUserProvisionFailed`, `ComputeClusterUserDeprovisioned`, `ComputeClusterUserDeletionFailed` |

The [event bus](../../../docs/architecture.md#event-bus) retries failed handlers.

## Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| A new member gets `Invalid account` right after being added | The association was written before the cluster could resolve the user | Raise `association_provision_grace` |
| A member waits for access after being added | The account was not provisioned yet, so its provision event writes the association after `association_provision_grace` | Expected |
| All calls return 401 | The JWT expired | Issue a new token with `scontrol token` |

## Development

The `slurmrestd` client is `connectors/SLURM/Rest-Client/pkg/client`. [`dev-ops/local-slurm`](../../../dev-ops/local-slurm/README.md)
runs a local SLURM 24.05 cluster.

The tests use `httptest` and need no `slurmrestd`:

```bash
# From the repository root
go test ./connectors/SLURM/Association-Mapper/...
go vet ./connectors/SLURM/Association-Mapper/...
```
