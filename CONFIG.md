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

# Configuration

Reference for the server's YAML file, environment variables, `core` keys and connector blocks. Connector keys are in
each connector's README, linked under [Connectors](#connectors). For a local stack, follow [INSTALL.md](INSTALL.md).
[`config/custos.yaml`](config/custos.yaml) is the complete sample.

## The config file

The server reads one YAML file at startup, `config/custos.yaml` by default. Set `CONFIG_PATH` to read another:

```bash
CONFIG_PATH=/etc/custos/config.yaml ./custos
```

The server exits if it cannot read or parse the file. On success it logs the path:

```json
{
  "time": "2026-06-12T10:30:45Z",
  "level": "INFO",
  "msg": "loaded config",
  "path": "config/custos.yaml"
}
```

## Environment variable substitution

Before parsing, the server replaces each `${VAR_NAME}` in the file with that variable's value.
`${VAR_NAME:-default}` takes `default` when the variable is unset or empty.

```yaml
core:
  database:
    url: "${DATABASE_DSN}"
```

```bash
export DATABASE_DSN="postgres://admin:admin@localhost:5432/custos?sslmode=disable"
./custos
```

| Variable state                      | Result in the file |
|-------------------------------------|--------------------|
| set                                 | its value          |
| set to the empty string, or not set | the empty string   |

An unset variable is not an error, so a typo leaves the value empty. Write numeric values unquoted, so YAML
reads them as numbers.

[`.env.example`](.env.example) lists the variables the sample file uses, with local defaults.

## Environment variables read directly

The server reads only this from the environment, not the YAML file.

| Variable                       | Default              | Purpose                                                                                                                                                                                                        |
|--------------------------------|----------------------|----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `CONFIG_PATH`                  | `config/custos.yaml` | Location of the config file.                                                                                                                                                                                   |

## Core keys

The `core` block configures the server itself.

```yaml
core:
  database:
    url: "${DATABASE_DSN}"
  api:
    port: 8080
  log_level: "info"
  auth:
    oidc:
      issuer: "${OIDC_ISSUER_URL}"
      audience: "${OIDC_AUDIENCE}"
    cache_ttl: "30s"
  users:
    reserved_usernames: [ root, daemon, slurm, ... ]
```

The Default column gives the sample's value; the server has no defaults of its own. A number or duration key that is
unset, zero or negative stops startup with an error that names the key.

| Key                             | Default  | Notes                                                                                                                                                                                          |
|---------------------------------|----------|------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `core.database.url`             | required | PostgreSQL DSN, opened with the `pgx` driver. Empty → the server exits with `database.url in config is required`.                                                                              |
| `core.database.max_open_conns`  | `25`     | Maximum open database connections. The sample reads `DB_MAX_OPEN_CONNS`.                                                                                                                       |
| `core.database.max_idle_conns`  | `5`      | Maximum idle database connections. The sample reads `DB_MAX_IDLE_CONNS`.                                                                                                                       |
| `core.api.port`                 | `8080`   | HTTP port of the API.                                                                                                                                                                          |
| `core.api.read_timeout`         | `30s`    | Longest time to read a request.                                                                                                                                                                |
| `core.api.write_timeout`        | `30s`    | Longest time to write a response.                                                                                                                                                              |
| `core.log_level`                | `info`   | `debug`, `info`, `warn` or `error`. Any other value stops startup.                                                                                                                              |
| `core.bootstrap_admin_email`    | unset    | Grants super_admin to the user with this email at startup. Creates a PENDING user if none exists. Skipped when super_admin already has a holder. The first sign-in links the OIDC `sub` to that user by email. The sample reads `CUSTOS_BOOTSTRAP_ADMIN_EMAIL`.|
| `core.auth.oidc.issuer`         | required | OIDC issuer URL. The verifier discovers the JWKS from `<issuer>/.well-known/openid-configuration`. Empty → boot fails with `core.auth.oidc.issuer is required`.                                |
| `core.auth.oidc.audience`       | required | Expected `aud` claim, usually the client ID registered with the provider. Empty → boot fails with `core.auth.oidc.audience is required`.                                                       |
| `core.auth.cache_ttl`           | `30s`    | How long a resolved caller and its privileges stay cached. A Go duration such as `30s` or `1m`. Above `60s` stops startup.                                                                  |
| `core.users.reserved_usernames` | empty    | Names a user cannot choose as their cluster login. The sample lists system, service and distribution accounts.                                                                                 |
| `core.users.username_prefix`    | `custos` | Prefix of generated logins. Required. The sample reads `POSIX_USERNAME_PREFIX`.                                                                                                                |
| `core.clusters`                 | empty    | Per-cluster properties: `id` and `login_host`, the host users SSH to. Connectors name their cluster by `id`.                                                                                   |
| `core.storage.max_quota_days`   | `90`     | How far ahead an administrator's quota may lapse.                                                                                                                                              |
| `core.storage.clusters`         | empty    | Each cluster's storage targets, made by a storage connector. See [storage](docs/storage.md).                                                                                                   |
| `core.call_timeout`             | `10s`    | Deadline for one SLURM connector call into the core service.                                                                                                                                   |
| `core.reconcile_interval`       | `5m`     | How often reconcilers re-declare desired state.                                                                                                                                                |
| `core.reconcile_timeout`        | `5m`     | Deadline for one SLURM association reconcile pass; no SLURM write starts after it, and `slurm_api.request_timeout` bounds each request.                                                     |
| `core.events.handler_timeout`   | `2m`     | Deadline for one delivery.                                                                                                                                                                     |
| `core.events.max_attempts`      | `10`     | Attempts before a delivery is marked failed.                                                                                                                                                   |
| `core.events.retry_base`        | `30s`    | First retry delay; it doubles each attempt.                                                                                                                                                    |
| `core.events.retry_max`         | `1h`     | Longest retry delay.                                                                                                                                                                           |

## Connectors

Each `connectors` entry maps a site-chosen name to one connector. `type` selects the loader.

```yaml
connectors:
  slurm-mapper: # any name
    type: "slurm-association-mapper"     # selects the loader
    enabled: true
    # connector keys
```

At startup the server goes through the blocks:

| Block                          | Behavior                                                                                                            |
|--------------------------------|---------------------------------------------------------------------------------------------------------------------|
| `enabled: false`               | Not loaded. Logs `connector is disabled` and stops keeping bus events for that type. The other keys are ignored.    |
| unknown `type`                 | Not loaded. Logs a warning. Startup continues.                                                                      |
| enabled, required keys missing | The connector logs it, records it in its health status, and is skipped. The VAST provisioner fails startup instead. |
| enabled, load error            | Startup fails.                                                                                                      |

`GET /connectors` reports each configured connector's status.

| Type                            | Keys                                                                                              |
|---------------------------------|---------------------------------------------------------------------------------------------------|
| `slurm-association-mapper`      | [SLURM Association-Mapper](connectors/SLURM/Association-Mapper/README.md#configuration)           |
| `slurm-usage-monitor`           | [SLURM Usage Monitor](connectors/SLURM/Usage-Monitor/README.md#configuration)                     |
| `comanage-identity-provisioner` | [COmanage Identity-Provisioner](connectors/COmanage/Identity-Provisioner/README.md#configuration) |
| `vast-storage-provisioner`      | [VAST-Provisioner](connectors/Storage/VAST-Provisioner/README.md#configuration)                   |
| `amie-processor`                | [AMIE Processor](connectors/ACCESS/AMIE-Processor/README.md#configuration)                        |
| `email-notifier`                | [Email Notifier](connectors/Notification/Email/README.md#configuration)                           |
| `temp-account`, `analytics`     | [Temporary accounts and analytics](#temporary-accounts-and-analytics), below                      |
| `airavata`                      | [Airavata](#airavata), below                                                                      |

To add a connector type, follow [docs/contributing/writing-a-connector.md](docs/contributing/writing-a-connector.md).

### Temporary accounts and analytics

The `temp-account` and `analytics` connectors take no keys beyond `type` and `enabled`.

### Airavata

| Key                      | Purpose                                                                        |
|--------------------------|--------------------------------------------------------------------------------|
| `base_url`               | The Airavata server                                                            |
| `service_token`          | Token of an Airavata service account with `user:create` that manages the group |
| `virtual_users_group_id` | The Airavata group `VIRTUAL` users join                                        |
| `request_timeout`        | Deadline for one Airavata call, sample `30s`                                   |

The connector is skipped when any key is empty or `request_timeout` is not a positive duration.
