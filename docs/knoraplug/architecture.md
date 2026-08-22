# Architecture

## Design outcome

KnoraPlug adds a complete external datasource path while preserving the
existing ingestion pipeline. External plugins implement the public gRPC
contract; a stable adapter implements the existing `datasource.Connector` and
routes each workspace call to its healthy runtime binding. Scheduling, Asynq,
diffing, tombstones, knowledge persistence, indexing, and sync logs remain
inside WeKnora.

The editable diagram is available as
[`assets/knoraplug-architecture.drawio`](assets/knoraplug-architecture.drawio),
with embedded editable [PNG](assets/knoraplug-architecture.drawio.png) and
[SVG](assets/knoraplug-architecture.drawio.svg) exports.

## Components

| Component | Responsibility |
|---|---|
| `api/plugin/v1` | Versioned public protobuf contract. |
| `sdk/plugin` | UDS server, HostService client, safe config envelope, strict sync emitter, contract harness. |
| `internal/extension.Manager` | Install, catalog hydration, per-instance locking, lifecycle, health, upgrade, rollback, events, audit. |
| `DockerRunner` | Non-root/read-only OCI runtime, resource limits, UDS mounts, network policy, inspection and cleanup. |
| `DockerAllowlistProvisioner` | Per-instance Docker `--internal` network and trusted dual-network proxy. |
| `DatasourceAdapter` | Converts plugin streams to the existing connector/streaming connector contracts and enforces host-side limits. |
| `ConnectorRegistry` | Concurrent dynamic registration, deterministic metadata snapshots, and connector ownership. |
| Plugin repository | Immutable catalog revisions, workspace instances with desired/observed generations, append-only events. |

## Lifecycle

Durable states are `installed → starting → running → degraded | stopped`.

1. Installation parses bounded YAML, validates compatibility, permissions,
   schema, resources, and OCI digest, then creates an immutable catalog revision.
2. Instance creation persists only non-secret workspace configuration.
3. Start creates an isolated candidate, verifies `GetInfo` against the catalog,
   calls `Start`, checks gRPC health and Docker inspection, persists the runtime
   observation, then publishes the workspace binding.
4. Upgrade and rollback start and health-check a candidate before atomically
   switching catalog revision and runtime binding. Existing calls retain a
   reference to the old binding and drain before its container is stopped.
5. A failed candidate is removed and the active digest remains published.

Desired `generation` increments on config or revision changes.
`observed_generation` advances only after a healthy runtime confirms it.
Repository updates use compare-and-swap to reject stale concurrent writers.

## Sync and checkpoint path

Each plugin item carries a sequence beginning at 1. The adapter durably passes
an item to the existing stream handler before accepting the next checkpoint.
A checkpoint is valid only when `through_sequence == last accepted sequence`,
never moves backwards, contains bounded valid JSON, and includes a batch ID.
If any item fails, the stream aborts before accepting a later cursor. The
DataSourceService marks plugin adapters as strict atomic-checkpoint connectors,
so a partially failed ingest cannot commit the plugin cursor.

## Persistence

PostgreSQL migration `000085` and SQLite migration `000012` create:

- `plugin_catalog`: immutable `(plugin_id, revision)` packages and digests;
- `plugin_instances`: workspace-scoped desired and observed state;
- `plugin_events`: append-only, cursor-paginated lifecycle/security history.

Important control-plane operations are also written to the existing audit log.
PostgreSQL and SQLite share the same repository contract and tests.

## Deployment scope

The hard isolation target is Linux Docker. The trusted WeKnora control plane
needs Docker CLI/daemon access, but plugin containers never receive the daemon
socket or repository mounts. A shared database deployment must nominate one
active KnoraPlug runner node; persisted `node_id` prevents another node from
silently taking over a live runtime. A distributed lease/fencing service is
outside this first datasource vertical slice, so lifecycle traffic should be
routed to the nominated node.
