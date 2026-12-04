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

# Writing a Connector

A connector is an adapter that brings external state (e.g. an HPC allocation
authority, an identity registry, a SLURM cluster) into Custos. This guide walks
through what a connector looks like, how the runtime loads it, and what to
write end-to-end.

If you only need a glossary or the runtime model, jump to the
[domain glossary](../glossary.md) or the
[architecture doc](../architecture.md).

---

## What you are building

A connector is a Go package. It is compiled into the main Custos server
(`cmd/server`) and loaded at startup. Connectors share the server's database
handle, event bus, HTTP router, and identity context. There is no separate
process and no remote call between the connector and core.

The common shapes are:

| Shape | Examples | What it does |
|---|---|---|
| HTTP-only | `connectors/TempAccount`, `connectors/Analytics` | Mounts `/connectors/<name>/*` routes that call into `pkg/service`. |
| Event subscriber | `connectors/COmanage/Identity-Provisioner`, `connectors/Notification/Email` | Subscribes to core events on `pkg/events.Bus` and reacts by talking to an external system. No routes, no goroutine. |
| Subscriber with reconciler | `connectors/SLURM/Association-Mapper` | Subscribes to events and also runs a periodic sweep that repairs what events missed. |
| Background worker | `connectors/SLURM/Usage-Monitor` | Runs a goroutine that polls an external system on an interval and records the results through the core service layer. No routes, no subscriptions. |
| Mixed | `connectors/ACCESS/AMIE-Processor`, `connectors/Storage/VAST-Provisioner` | Routes, workers, its own embedded migrations and an external API client. |

Pick the smallest shape that fits.

---

## Runtime model

Custos runs as a single binary. `cmd/server/main.go` opens the database, runs
migrations, builds the service layer, then calls
`connectors.LoadConnectorsFromConfig` to wire every enabled connector
into the same process.

Each connector exposes one entry point: a `LoadConnector` function with this
signature (see `internal/connectors/loader.go`).

```go
func(
	ctx context.Context,
	database *sqlx.DB,
	eventBus *events.Bus,
	coreService *service.Service,
	wg *sync.WaitGroup,
	router *identity.Router,
	connectorConfig *config.ConnectorConfig,
) error
```

What each argument is for:

- `ctx` — cancelled on shutdown. Pass it into background goroutines so they exit cleanly.
- `database` — the shared `*sqlx.DB`. Use it directly, or use `db.MigrateConnectorFS` to apply per-connector schema.
- `eventBus` — `pkg/events.Bus`. Subscribe here to react to core events; publish here when you want core or other
  connectors to react to yours.
- `coreService` — the central service layer. Call its methods (e.g. `coreService.CreateUser`,
  `coreService.CreateComputeAllocationMembership`) instead of going to stores yourself.
- `wg` — register every long-running goroutine with `wg.Add(1)` and `defer wg.Done()`. The server waits up to 30s for
  this group to drain on shutdown.
- `router` — `*identity.Router`. Register routes with `Public`, `RequireAuth`, or `RequirePrivilege`.
- `connectorConfig` — the YAML block keyed under your connector's name in `config/custos.yaml`. Use `GetStringField`,
  `GetNestedConfig`, etc. on `*config.ConnectorConfig` to read fields.

Return `nil` on success. Returning an error fails the whole server startup, so
prefer logging and returning `nil` for "config missing, skip me silently"
(the COmanage loader is the reference).

---

## Step by step: adding a connector

For a connector named `lustre-sync`.

### 1. Create the package directory

```
connectors/Lustre/Sync/
├── pkg/lustresync/
│   └── loader.go        // LoadConnector entry point
├── internal/
│   └── handlers.go      // HTTP handlers (if any)
└── README.md
```

If you also need database state, `db/` with `//go:embed` migrations; if you
need an external HTTP client, `internal/client/`; if you need workers,
`internal/worker/`. Mirror the shape of the closest existing connector.

### 2. Write `LoadConnector`

A minimum HTTP-only loader (`connectors/TempAccount/pkg/tempaccount/loader.go`
is the canonical small example):

```go
package lustresync

import (
	"context"
	"sync"

	"github.com/jmoiron/sqlx"

	"github.com/apache/airavata-custos/connectors/Lustre/Sync/internal"
	"github.com/apache/airavata-custos/internal/config"
	"github.com/apache/airavata-custos/pkg/events"
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/service"
)

func LoadConnector(
	ctx context.Context,
	_ *sqlx.DB,
	eventBus *events.Bus,
	coreService *service.Service,
	wg *sync.WaitGroup,
	router *identity.Router,
	connectorConfig *config.ConnectorConfig,
) error {
	handlers := internal.NewHandlers(coreService)
	handlers.RegisterRoutes(router)
	return nil
}
```

### 3. Register in the central loader

Declare the connector's type name once, in your loader package:

```go
const Type = "lustre-sync"
```

This is the `type:` value your `config/custos.yaml` block uses, and the name
the event bus saves your subscriptions under, so it must stay the same across
releases. Pick a kebab-case identifier; the convention is `<connector-name>`
or `<system>-<role>`.

Then open `internal/connectors/loader.go` and add two lines.

Import:

```go
"github.com/apache/airavata-custos/connectors/Lustre/Sync/pkg/lustresync"
```

Add an entry to the `connectorLoaders` map, keyed on the constant:

```go
connectorLoaders := map[string]func(...){
	// ...existing entries...
	lustresync.Type: lustresync.LoadConnector,
}
```

### 4. Add a YAML config block

In `config/custos.yaml`:

```yaml
connectors:
  # ...existing blocks...
  lustre-sync:
    type: "lustre-sync"       # must match the string in connectorLoaders
    enabled: true
    api:
      url: "${LUSTRE_API_URL}"
      token: "${LUSTRE_API_TOKEN}"
```

Top-level fields (`type`, `enabled`) are parsed by
`internal/config/config.go`. Everything else (e.g. `api.url`, `api.token`)
lands inside `ConnectorConfig.Config` and you read it in your loader. Use
`${VAR}` interpolation for secrets so they come from `.env`.

A disabled connector is skipped; an unknown `type:` is logged and skipped.

### 5. Read the config in your loader

Most connectors read a nested group with `GetNestedConfig` and type-assert each leaf:

```go
if api, err := connectorConfig.GetNestedConfig("api"); err == nil {
	if url, ok := api["url"].(string); ok {
		cfg.URL = url
	}
	if token, ok := api["token"].(string); ok {
		cfg.Token = token
	}
}
```

`GetStringField`, `GetIntField` and `GetDurationField` read top-level fields.
`connectors/Notification/Email/pkg/email/loader.go` uses the first two. An unset `${VAR}` reads as the empty string
([substitution](../../CONFIG.md#environment-variable-substitution)).

Two patterns, pick one:

- **YAML-only.** Simplest. Recommended for new connectors. TempAccount is the example.
- **YAML with env fallback.** Read YAML, fall back to env vars if any required field is missing. The COmanage loader is
  the canonical reference: see `LoadConnector` for the orchestration, `loadConfigFromConnectorConfig` for the YAML
  reader, and `loadConfigFromEnv` for the env fallback in
  `connectors/COmanage/Identity-Provisioner/pkg/comanage/loader.go`.

If required config is missing, log and `return nil` so the connector skips
without failing the whole server. Do not panic. Do not return an error unless
the misconfiguration is genuinely fatal (e.g., embedded migrations failed to
apply).

### 6. Register routes (if you have any)

The router has three modes. Pick the right one per route.

```go
// Public: no JWT required.
router.Public("GET /connectors/lustre-sync/healthz", h.health)

// RequireAuth: a verified caller who has onboarded and accepted the user agreement. No privilege.
router.RequireAuth("GET /connectors/lustre-sync/me", h.getSelf)

// RequirePrivilege: verified caller AND the named privilege key. 403 if absent.
router.RequirePrivilege("POST /connectors/lustre-sync/sync", SyncWrite, h.runSync)
```

API surface in `pkg/identity/middleware.go`. Mount everything under
`/connectors/<your-name>/...` to keep namespaces clean. `RequireScoped` and
`RequireAuthWithoutUserConsent` are described in the
[architecture doc](../architecture.md#identity-and-authentication).

Privilege keys use the `<owner>:<scope>:<action>` shape and live in a runtime registry. Declare your connector's keys in
a `privileges.go` inside your connector's server package and register them at startup:

```go
const (
	SyncRead  models.PrivilegeKey = "lustre-sync:sync:read"
	SyncWrite models.PrivilegeKey = "lustre-sync:sync:write"
)

func init() {
	models.Register(SyncRead, SyncWrite)
}
```

The AMIE connector's `server/privileges.go` is the shipping example. Do not add connector keys to
`pkg/models/privilege.go`; that file holds core keys only. See [docs/privileges.md](../privileges.md) for the catalog
and add your keys to its table.

### 7. Database state (if you need it)

If your connector owns its own tables:

**a. Put numbered migration pairs in `connectors/Lustre/Sync/db/migrations/`:**

```
db/migrations/000001_initial_schema.up.sql
db/migrations/000001_initial_schema.down.sql
```

Every `.sql` file must carry the Apache license header.

**b. Embed them with `embed.FS`** — `connectors/Lustre/Sync/db/embed.go`:

```go
package db

import "embed"

//go:embed migrations/*.sql
var migrationFS embed.FS

// MigrationFS exposes the embedded migrations to the host's migration runner.
func MigrationFS() embed.FS { return migrationFS }
```

**c. Apply them at the top of `LoadConnector`,** before you build stores or
spawn workers:

```go
import (
	lustredb "github.com/apache/airavata-custos/connectors/Lustre/Sync/db"
	"github.com/apache/airavata-custos/internal/db"
)

func LoadConnector(ctx context.Context, database *sqlx.DB, ...) error {
	if err := db.MigrateConnectorFS(database, lustredb.MigrationFS(), "migrations", "lustre"); err != nil {
		return err
	}
	// ...rest of loader...
}
```

The fourth argument (`"lustre"`) is the connector slug. It becomes the suffix
of the per-connector version-tracking table: `schema_migrations_lustre`. Pick
a short, stable identifier matching `^[a-z][a-z0-9_]{0,30}$`; you cannot change it later without orphaning
your migration history.

Per-connector tracking means connectors version their schema independently of
core and of one another. AMIE is the existing example: see
`connectors/ACCESS/AMIE-Processor/db/embed.go` for the embed and the top of
`connectors/ACCESS/AMIE-Processor/pkg/amie/loader.go` for the apply call.

### 8. Background goroutines (if you need them)

If you have a poller, processor, or any other long-running goroutine:

```go
wg.Add(1)
go func() {
	defer wg.Done()
	poller.Run(ctx) // honour ctx.Done() inside Run
}()
```

A worker has 30 seconds after `ctx` is cancelled to exit (see [architecture](../architecture.md#the-loadconnector-contract)).
Work that may take longer must persist state so the next start resumes.

### 9. Event bus (if you publish or subscribe)

`pkg/events.Bus` is a publish/subscribe bus backed by PostgreSQL. The core
service layer publishes a domain event in the same transaction as the change
it describes (a user is created, a membership is updated, and so on). The bus
stores the event with one delivery row per subscriber, and a worker in the
server calls each subscriber's handler until the delivery succeeds or gives up. 
Nothing is lost when the server restarts or a handler fails.

Event types are typed constants in `pkg/events/types.go`, such as `UserCreateEvent` (`user::create`). Each entity
has a file of typed subscribe helpers, for example `user_subscribe.go` and `compute_cluster_user_subscribe.go`.
The helpers, such as `SubscribeUserCreated` and `SubscribeComputeClusterUserApproved`, decode the payload for you.

A connector that owns an entity defines its own event types beside it, publishes them with `Bus.Publish` in the
same transaction as the write, and subscribes with `events.SubscribeTyped`. The SLURM Association-Mapper does this
for QoS in `internal/qos`.
Renaming an event needs a migration of its stored name ([event bus](../architecture.md#event-bus)).

**Subscribing.** Register inside `LoadConnector`, under your connector's`Type` name. 
The bus saves the subscription under that name, so it has to be the same on every start.

```go
type Subscriber struct {
	bus  *events.Bus
	core *service.Service
}

func (s *Subscriber) RegisterSubscribers(subscriber string) {
	s.bus.SubscribeComputeClusterUserApproved(subscriber, s.handleApproved)
}

func (s *Subscriber) handleApproved(ctx context.Context, cu models.ComputeClusterUser) error {
	// ...react...
	return nil
}

// In LoadConnector:
subscriber.RegisterSubscribers(Type)
```

The COmanage `Subscriber` in `internal/subscribers/cluster_user.go` is a small working example.

Rules for a handler:

- **Return an error when the work is not done.** The bus retries the delivery
  with backoff, 30 seconds at first and up to an hour, ten attempts in all. A
  handler that logs and returns nil marks the delivery succeeded, and nobody
  looks at it again.
- **Wrap `events.ErrPermanent` when a retry cannot help**, for example a row
  with data the handler can never use. The delivery fails at once instead of
  retrying for hours.
- **Return an `events.ConflictError` when the endpoint changed what you last
  applied.** The delivery pauses with its diffs until an admin re-checks or
  overrides; `events.ConflictOverridden(ctx)` tells the handler to write over them.
- **Be safe to run twice for the same event.** A retry, a crash before the
  outcome is recorded, or a restart can each call the handler again. Check
  before you create, and make an update set the final state rather than add
  to it.
- **Finish within two minutes.** The handler's context has that timeout. Long work belongs in a background goroutine.
- A panic counts as a failed attempt. It is logged and retried like an error.

The handler's context carries the trace id and source of the request that
published the event, so audit rows the handler writes join that trace.

**While your connector is down.** The subscription is saved, so an event
published while your connector is not loaded, or before it loads at startup,
gets a delivery row and waits. It is delivered once the connector is loaded
again. Setting `enabled: false` in the config removes the subscription, so no
new deliveries are written for a connector that was turned off on purpose.
Removing a subscribe call from your code drops that subscription on the next start.

Every delivery attempt writes an `audit_events` row under the event's trace,
with the subscriber as the source. Deliveries can be listed and a failed one
retried through `GET /events/deliveries` and
`POST /events/deliveries/{id}/retry`. `GET /events/subscriptions` shows which
subscribers are loaded.

**Publishing.** All current publishes come from the core service layer
(`pkg/service/*`). A connector can publish too, from its own service layer,
inside the transaction that makes the change:

```go
if err := eventBus.Publish(ctx, tx, events.SomeEvent, payload); err != nil {
	return err
}
```

Nothing is stored when the event has no subscriber. `PublishSync` calls the
handlers in the caller's goroutine and stores nothing. Use it only when the
caller has to wait for the result (rare).

### 10. Mark core when the work is done

A connector that creates accounts on the cluster must call
`coreService.MarkComputeClusterUserProvisioned` once each account exists. For an allocation group it calls
`MarkComputeAllocationGroupProvisioned`. The SLURM Association-Mapper, the VAST-Provisioner and
the `account-ready` email act only on marked accounts. In this repository, only the COmanage connector sets the mark.

### 11. Audit rows (and `audit_extras` if you have your own references)

Each action an operator may need to trace leaves a row in `audit_events`. Three cases:

**A `coreService` method that audits itself**, such as `ApproveComputeClusterUser`. Nothing more to do. Pass
`r.Context()` through unchanged so the row joins your trace.

**A plain create, update or delete**, such as `CreateUser`. It writes no audit row. Write one yourself if the action
must appear without a subscriber.

**Anything else worth auditing.** Use `coreService.CreateAuditEvent`:

```go
_, _ = svc.CreateAuditEvent(ctx, &models.AuditEvent{
	EventType:  "LustreQuotaSyncStarted",
	EntityType: "ComputeAllocation",
	EntityID:   alloc.ID,
	Source:     "lustre",
})
```

`trace_id`, `span_id`, and `parent_span_id` are read from `ctx` and stamped
automatically.

**If you need connector-specific references on the audit row** (the way AMIE
keeps `packet_id` and `event_id`), create a `<connector>_audit_extras` table.
Same shape as AMIE's:

```sql
CREATE TABLE amie_audit_extras
(
    audit_event_id VARCHAR(255) NOT NULL,
    packet_id      VARCHAR(255) NOT NULL,
    event_id       VARCHAR(255) NULL,
    PRIMARY KEY (audit_event_id),
    CONSTRAINT fk_amie_audit_extras_event
        FOREIGN KEY (audit_event_id) REFERENCES audit_events (id) ON DELETE CASCADE
    -- plus any FKs to your connector's own tables
);
```

Write the extras row in the **same transaction** as the audit row so the two
stay consistent. AMIE composes a connector-side audit service around the
core audit store plus its own extras store. See
`connectors/ACCESS/AMIE-Processor/store/audit_store.go` for the extras-store
shape and `connectors/ACCESS/AMIE-Processor/service/audit_service.go` for the
composition.

For the full convention (what columns the core `audit_events` table carries,
why extras tables exist, how the unified trace view joins them), see the
[architecture doc](../architecture.md#audit-conventions).

---

## OpenAPI generation

Custos generates per-connector OpenAPI specs from swag annotations in Go
source. You annotate your handlers, declare a `//go:generate` directive, and
`make gen-api` writes the spec. AMIE and Analytics ship specs.

### Annotate the loader and handlers

At the top of your loader package (above `LoadConnector`), set the API
metadata:

```go
// @title       Lustre Sync Connector API
// @version     0.1.0
// @description REST endpoints for the Lustre Sync connector, all under /connectors/lustre-sync/.
// @host        localhost:8080
// @BasePath    /
// @securityDefinitions.apikey BearerAuth
// @in          header
// @name        Authorization
func LoadConnector(...) error { ... }
```

Annotate each handler with `@Summary`, `@Tags`, `@Param`, `@Success`, `@Router`
etc. Copy the shape from `connectors/ACCESS/AMIE-Processor/server/handlers.go`
or any AMIE handler.

### Declare the generate directive

Two lines, in the same file as `LoadConnector` (see
`connectors/ACCESS/AMIE-Processor/pkg/amie/loader.go` for the pattern):

```go
//go:generate go run github.com/swaggo/swag/cmd/swag init -g loader.go -d .,../../server,../../store -o ../../api --outputTypes yaml --parseDependency --useStructName
//go:generate mv ../../api/swagger.yaml ../../api/lustre-sync.openapi.yaml
```

What each swag flag does:

- `-g loader.go` — the entry-point file with the `@title` / `@host` / etc. annotations
- `-d .,../../server,../../store` — additional dirs to scan for handler annotations. List every package whose handler or
  model types appear in the spec
- `-o ../../api` — output directory (writes `swagger.yaml`)
- `--outputTypes yaml` — yaml only, no json
- `--parseDependency` — follow imported types so external structs render properly
- `--useStructName` — use Go struct names in the spec rather than fully-qualified import paths

The `mv` step renames swag's default `swagger.yaml` to a connector-specific
filename so multiple specs can live side by side. The output goes to
`connectors/Lustre/Sync/api/lustre-sync.openapi.yaml`.

### Generate and verify

```bash
# from repo root
make gen-api          # runs `go generate ./...` over the whole repo
make verify-no-drift  # fails if the committed spec is stale
```

Commit the generated `.openapi.yaml` alongside your code change. CI does not run `make verify-no-drift`, so run it
yourself before you push.

---

## Testing

Two tiers: unit tests (default) and integration tests (build tag).

### Unit tests

Use `httptest` and table-driven tests. No DB, no network. These run in the
default `go test ./...` from the repo root.

For routes that need a verified caller on context, build the context yourself
using `pkg/identity`. The AMIE handlers test
(`connectors/ACCESS/AMIE-Processor/server/handlers_test.go`) is the canonical
example:

```go
import (
	"github.com/apache/airavata-custos/pkg/identity"
	"github.com/apache/airavata-custos/pkg/models"
)

ctx := identity.WithCaller(req.Context(), &identity.Caller{UserID: "u-1"})
ctx = identity.WithPrivilegesForTest(ctx, []models.PrivilegeKey{SyncRead, SyncWrite})
req = req.WithContext(ctx)
srv.ServeHTTP(rr, req)
```

The handler then sees a caller with the named privileges, without going
through the JWT verifier.

### Integration tests

Mark the file with `//go:build integration` on the first line. Then provide
the database DSN via env var and run with the tag:

```bash
export CORE_TEST_DATABASE_DSN='postgres://admin:admin@localhost:5432/custos_test?sslmode=disable'
go test -tags integration ./connectors/Lustre/Sync/...
```

The dev compose stack on `:5432` is sufficient. If your tests need destructive
fixtures (truncate tables, seed deterministic rows), spin up your own
isolated stack under `dev-ops/local-<connector>/` so the dev DB stays
untouched. AMIE is the existing example.

[CONTRIBUTING.md](../../CONTRIBUTING.md) covers the full test pyramid,
including the AMIE-specific isolated stack on `:5433`.

---

## Common pitfalls

- **Returning an error for "config missing".** If your connector's required config (API URL, credentials, etc.) isn't
  set in `config/custos.yaml` or the environment, do NOT return an error from `LoadConnector`. Any error here fails the
  **whole server startup** — core and every other connector are blocked, not just yours. Instead, log a warning and
  `return nil`. Your connector silently does nothing; the rest of the server boots cleanly.

- **Not registering background goroutines with `wg`.** When you spawn a long-running goroutine in `LoadConnector`, you
  must call `wg.Add(1)` first and `defer wg.Done()` inside it. The server uses that WaitGroup to track background work
  and gives it up to 30 seconds to drain on shutdown. If your goroutine isn't on the WaitGroup, the server doesn't know
  it exists; it cancels `ctx` and exits while your goroutine is still mid-flight. Anything in progress gets cut off — a
  transaction may commit half-done, an external reply may never get sent, audit rows may be missing entries. The pattern
  is:
  ```go
  wg.Add(1)
  go func() {
      defer wg.Done()
      yourWorker.Run(ctx) // honour ctx.Done() inside
  }()
  ```
- **Returning nil from an event handler that did not finish.** The delivery is marked succeeded and never retried.
  Return the error, or wrap `events.ErrPermanent` when a retry cannot help.
- **Mounting routes outside `/connectors/<name>/...`.** A conflicting pattern panics at startup; a more specific one
  silently takes another connector's requests.
- **Bypassing `coreService` for domain mutations.** Use `coreService.CreateUser`, `CreateComputeAllocationMembership`,
  etc., so transactions and audit rows stay consistent. Composing connector-side stores around `internal/store` types is
  fine when you are wrapping core (e.g. AMIE builds an audit service over `corestore.NewAuditEventStore`), but never
  call a core store to mutate users, projects, or allocations directly — go through `coreService`.
- **Forgetting to regenerate the OpenAPI spec.** The committed spec drifts from the code; run `make gen-api`, then
  `make verify-no-drift`.
- **Unformatted Go code.** CI fails its `gofmt -l` check.
- **Skipping license headers** on new `.go` and `.sql` files. The file does not meet ASF policy.

---|---|---|
| Returning an error from `LoadConnector` when config is missing | The **whole server** fails to start, core and all other connectors included | Log a warning and `return nil`; the connector does nothing and the rest boots |
| Starting a goroutine without `wg` | Shutdown does not wait for it; transactions, replies and audit rows are cut off | `wg.Add(1)` before `go`, `defer wg.Done()` inside, honour `ctx.Done()` |
| Returning `nil` from an event handler that did not finish | The delivery is marked succeeded and never retried | Return the error, or wrap `events.ErrPermanent` when a retry cannot help |
| Mounting routes outside `/connectors/<name>/...` | A conflicting pattern panics at startup. A more specific one silently takes another connector's requests | Keep all routes under your prefix |
| Mutating domain rows without `coreService` | Transactions, events and audit rows drift apart | Call `coreService` methods. Never mutate users, projects or allocations through a store. Wrapping a core store to extend core is fine, as AMIE's audit service does |
| Not regenerating the OpenAPI spec | The committed spec drifts from the code | `make gen-api`, then `make verify-no-drift` |
| Unformatted Go code | CI fails its `gofmt -l` check | Run `gofmt -w` |
| Missing license header on a new `.go` or `.sql` file | The file does not meet ASF policy | Copy the header from a neighbouring file |

---

## Where to look next

- Smallest working sample: `connectors/TempAccount/`.
- Event-subscriber sample: `connectors/COmanage/Identity-Provisioner/`.
- Full-shape sample: `connectors/ACCESS/AMIE-Processor/` (HTTP + workers + DB + external client).
- Router API: `pkg/identity/middleware.go`.
- Central loader and the registration map: `internal/connectors/loader.go`.
- Privilege catalog: `pkg/models/privilege.go`.
- Architecture and audit conventions: [`docs/architecture.md`](../architecture.md).
- Domain terms: [`docs/glossary.md`](../glossary.md).
