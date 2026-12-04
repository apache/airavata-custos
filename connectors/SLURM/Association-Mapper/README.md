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

Events apply each change as it happens. A periodic sweep applies any member association change an event missed or applied too early.

| Event | Action |
|---|---|
| `compute_allocation::create` | Create the SLURM account, named after the allocation in lowercase, under its organization |
| `compute_allocation::update` | Remove all members' associations when the allocation leaves `ACTIVE`; while `ACTIVE`, restore members' associations, then write the account's QoS and resource limits |
| `compute_allocation::delete` | Remove all members' associations. The account stays, so its job history remains attributable. |
| `compute_allocation_membership::create` | Write the member's association |
| `compute_allocation_membership::update` | Rewrite the association with the member's QoS and resource limits while `ACTIVE`; remove it otherwise |
| `compute_allocation_membership::delete` | Remove the member's association on that allocation only |
| `compute_cluster::update` | Write the cluster's resource limits on its `root` account |
| `slurm_qos::create`, `::update` | Write the QoS, clearing TRES limits it no longer sets |
| `slurm_qos::delete` | Delete the QoS |
| `slurm_allocation_qos::update` | Write the account's QoS, as `compute_allocation::update` does |
| `slurm_membership_qos::update` | Rewrite the member's association, as `compute_allocation_membership::update` does |

An association has no partition, so the cluster's partition settings decide where jobs run. A member's association
gets the member's own QoS, else the allocation's, and only the member's own resource limits; SLURM applies the
account's limits above them. QoS names are global per slurmdbd. Writes keep TRES limits
set outside Custos. A resource limit maps to SLURM as:

| Limit field | SLURM |
|---|---|
| `limit` | `GrpTRES` |
| `max_minutes` | `GrpTRESMins` |
| `max_per_job` | `MaxTRESPerJob` |
| `max_per_user` (QoS only) | `MaxTRESPerUser` |

The connector owns QoS: the `slurm_qos`, `slurm_allocation_qos` and `slurm_membership_qos` tables come from its
migrations in `db/migrations`, and its routes sit under `/connectors/slurm` ([api/slurm.openapi.yaml](api/slurm.openapi.yaml)).

Before writing an association, the connector makes `none` the user's default account. `none` runs no jobs, so each job
must name the allocation it charges.

An association needs the member's cluster account on the cluster. The membership event writes it only if the account is
already provisioned, such as by the COmanage Identity-Provisioner. Otherwise the sweep writes it. An account never
marked provisioned gets no association.

The sweep waits `association_provision_grace` after provisioning, until the account reaches the directory and the name
cache. An association written earlier makes `slurmctld` cache a failed uid lookup and reject the user's jobs.

The sweep runs at startup, then every `association_reconcile_interval`. Per cluster, it compares SLURM's associations
with those the allocations call for. It writes what is missing or drifted and removes stale member associations. It
skips associations on accounts Custos does not manage and the account-level records that carry an allocation's limits.
An empty desired set usually means a failed lookup, so the sweep removes nothing and logs a warning.

## Conflicts

Each association and QoS write first reads the object from SLURM. Custos records what it last applied to each object.
A property SLURM changed since then is a conflict. An object Custos has no record for has none, so its first write takes
it over. A conflict pauses the event's delivery with its diffs, shown under Resources, Conflicts. An admin fixes SLURM and
re-checks, or allows Custos to override. A TRES type SLURM does not know comes from `slurm.conf`, so an override cannot
fix it. The sweep skips conflicts; the next event surfaces them.

## Configuration

Settings are in the `connectors.slurm-mapper` block of [`config/custos.yaml`](../../../config/custos.yaml).

| YAML key | Variable | Purpose |
|---|---|---|
| `slurm_api.url` | `SLURM_API` | `slurmrestd` base URL, such as `https://slurm.example.org:6820` |
| `slurm_api.username` | `SLURM_USER` | SLURM user, sent as `X-SLURM-USER-NAME` |
| `slurm_api.token` | `SLURM_TOKEN` | JWT for that user, sent as `X-SLURM-USER-TOKEN` |
| `slurm_api.version` | `SLURM_API_VERSION` | Minor version only, such as `40` for `v0.0.40`. `slurmrestd -d list` shows supported versions. |
| `association_reconcile_interval` | | Sweep interval, default `5m`. It bounds the wait after a lost event. |
| `association_provision_grace` | | How long the sweep holds back a just-provisioned account, default `30s` |

A missing or empty YAML value falls back to the variable in the second column. If any `slurm_api` setting is still
empty, the connector skips loading. It logs
`SLURM API credentials not fully provided, skipping SLURM Association Mapper connector` and reports the gap on
`GET /connectors`.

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

The event handlers write audit rows with `source=slurm`. The sweep writes none.

| Entity | Event types |
|---|---|
| `compute_allocation` | `ComputeAllocationCreationSucceeded`, `ComputeAllocationCreationFailed`, `ComputeAllocationProvisioned`, `ComputeAllocationDeprovisioned`, `ComputeAllocationUpdateFailed`, `ComputeAllocationDeletionFailed` |
| `compute_cluster` | `ComputeClusterUpdateSucceeded`, `ComputeClusterUpdateFailed` |
| `slurm_qos` | `SlurmQoSCreationSucceeded`, `SlurmQoSCreationFailed`, `SlurmQoSUpdateSucceeded`, `SlurmQoSUpdateFailed`, `SlurmQoSDeletionSucceeded`, `SlurmQoSDeletionFailed` |
| `compute_allocation_membership` | `ComputeAllocationMembershipCreationSucceeded`, `ComputeAllocationMembershipCreationFailed`, `ComputeAllocationMembershipDeprovisioned`, `ComputeAllocationMembershipUpdateSucceeded`, `ComputeAllocationMembershipUpdateFailed`, `ComputeAllocationMembershipDeletionFailed` |

The [event bus](../../../docs/architecture.md#event-bus) retries failed handlers.

## Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| A new member gets `Invalid account` right after being added | The association was written before the cluster could resolve the user | Raise `association_provision_grace` |
| A member waits minutes for access | The event came before provisioning, so the sweep writes the association | Expected. Lower `association_reconcile_interval` to shorten the wait |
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
