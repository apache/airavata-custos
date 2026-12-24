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
| `compute_allocation::update` | Remove all members' associations when the allocation leaves `ACTIVE`, restore them when it returns |
| `compute_allocation::delete` | Remove all members' associations. The account stays, so its job history remains attributable. |
| `compute_allocation_resource_mapping::create`, `::update` | Set the account's `GrpTRESMins` on `billing` from the allocation's mapped SUs |
| `compute_allocation_resource_mapping::delete` | Drop the mapping's SUs from the account's `GrpTRESMins` |
| `compute_allocation_membership::create` | Write the member's association |
| `compute_allocation_membership::update` | Remove the association when the membership leaves `ACTIVE`, write it again when it returns |
| `compute_allocation_membership::delete` | Remove the member's association on that allocation only |
| `compute_cluster_user::provision` | Write the associations of the user's memberships that were waiting for the account |
| `compute_allocation_membership_resource_quota::create`, `::update`, `::delete` | Rewrite the member's association with limits from all of their quotas |

A member's association sets no QoS or partition, so the account's QoS and the cluster's partition settings
apply. Quotas on two resources become one `GrpTRESMins` limit on `billing`, their sum.

Before writing an association, the connector makes `none` the user's default account. `none` runs no jobs, so each job
must name the allocation it charges.

A membership write checks the member's associations first. A partition association, which Custos does
not write, is a conflict: the event fails, changes nothing, and names what it found in the audit row. Resolve a
conflict on the cluster, then retry the failed event. A removal checks nothing and also removes partition associations.
A mapping deletion fails the same way when the account's SU cap differs from the mappings.

An association needs the member's cluster account on the cluster. The membership event writes it only if the account is
already provisioned, such as by the COmanage Identity-Provisioner. Otherwise the provision event does. An account never
marked provisioned gets no association.

The sweep waits `association_provision_grace` after provisioning, until the account reaches the directory and the name
cache. An association written earlier makes `slurmctld` cache a failed uid lookup and reject the user's jobs.
The provision event waits the same.

The sweep runs at startup, then every `core.reconcile_interval`. Per cluster, it compares SLURM's associations
with those the allocations call for. It writes what is missing or drifted and removes stale member associations. It
skips associations on accounts Custos does not manage and the account-level records that carry an allocation's limits.
It skips a cluster whose associations it cannot read.
It leaves an active member's associations in an account as they are, and logs a warning, if any of them is a conflict.
An empty desired set usually means a failed lookup, so the sweep removes nothing and logs a warning.

## QoS and reservations

`GET /connectors/slurm/projects` lists the QoS and reservations of each project with an active allocation and an account
on the cluster `slurmrestd` serves, and `PUT /connectors/slurm/projects/{id}` changes one project's. SLURM stores both
and who has them, so a renewal keeps them. Members inherit them. `POST /connectors/slurm/reservations` creates a
reservation for some projects from a name, a timespan, nodes and flags; `GET /connectors/slurm/reservation-options`
lists the nodes and flags to pick from. Cluster admins define the QoS, and edit and delete reservations, in SLURM.

- The `PUT` body holds `qos`, `reservations` or both. Each is the complete new list; one left out stays as it is.
- SLURM copies the QoS onto a member whenever their SU cap changes. Later QoS changes do not reach that member.
- Only reservations that already allow some accounts, and list no users or groups, can be assigned.
- Creating a reservation refuses a name already in use, which SLURM would overwrite.
- Creating or changing a reservation needs `slurm_api.version` 43 (SLURM 25.05) or later.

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

## Operations

The event handlers and the project routes write audit rows with `source=slurm`. The sweep writes none.

| Entity | Event types |
|---|---|
| `compute_allocation` | `ComputeAllocationCreationSucceeded`, `ComputeAllocationCreationFailed`, `ComputeAllocationProvisioned`, `ComputeAllocationDeprovisioned`, `ComputeAllocationUpdateFailed`, `ComputeAllocationDeletionFailed` |
| `compute_allocation_resource_mapping` | `ComputeAllocationResourceMappingCreationSucceeded`, `ComputeAllocationResourceMappingCreationFailed`, `ComputeAllocationResourceMappingUpdateSucceeded`, `ComputeAllocationResourceMappingUpdateFailed`, `ComputeAllocationResourceMappingDeletionSucceeded`, `ComputeAllocationResourceMappingDeletionFailed` |
| `compute_allocation_membership` | `ComputeAllocationMembershipCreationSucceeded`, `ComputeAllocationMembershipCreationFailed`, `ComputeAllocationMembershipDeprovisioned`, `ComputeAllocationMembershipUpdateSucceeded`, `ComputeAllocationMembershipUpdateFailed`, `ComputeAllocationMembershipDeletionFailed` |
| `compute_allocation_membership_resource_quota` | `ComputeAllocationMembershipResourceQuotaCreationSucceeded`, `ComputeAllocationMembershipResourceQuotaCreationFailed`, `ComputeAllocationMembershipResourceQuotaUpdateSucceeded`, `ComputeAllocationMembershipResourceQuotaUpdateFailed`, `ComputeAllocationMembershipResourceQuotaDeletionSucceeded`, `ComputeAllocationMembershipResourceQuotaDeletionFailed` |
| `project` | `SlurmQoSChanged`, `SlurmReservationChanged`, `SlurmReservationCreated` |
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
