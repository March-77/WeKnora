# Operations guide

## Prerequisites

- Linux host with Docker Engine and Docker CLI available to the trusted WeKnora process.
- PostgreSQL or SQLite migrations applied by normal WeKnora startup.
- One nominated active KnoraPlug runner node per shared database.
- Registry access to digest-pinned plugin images.
- A built, trusted egress proxy image for manifests using `allowlist`.

Build and publish the proxy from the repository root:

```bash
docker build -f docker/Dockerfile.knoraplug-egress-proxy \
  -t registry.example/weknora/knoraplug-egress-proxy:1 .
docker push registry.example/weknora/knoraplug-egress-proxy:1
docker buildx imagetools inspect registry.example/weknora/knoraplug-egress-proxy:1
```

Configure the resulting digest, never a mutable production tag:

```yaml
extensions:
  enabled: true
  runtime: docker
  docker_binary: docker
  egress_proxy_image: registry.example/weknora/knoraplug-egress-proxy@sha256:<digest>
  state_dir: /var/lib/weknora/plugins
  runtime_dir: /run/weknora/plugins
  node_id: knoraplug-runner-a
```

Environment overrides are available for the common deployment fields:

```bash
WEKNORA_EXTENSIONS_ENABLED=true
WEKNORA_EXTENSIONS_DOCKER_BINARY=/usr/bin/docker
WEKNORA_EXTENSIONS_EGRESS_PROXY_IMAGE=registry.example/weknora/proxy@sha256:<digest>
WEKNORA_EXTENSIONS_STATE_DIR=/var/lib/weknora/plugins
WEKNORA_EXTENSIONS_RUNTIME_DIR=/run/weknora/plugins
WEKNORA_EXTENSIONS_NODE_ID=knoraplug-runner-a
```

Resource ceilings, timeouts, pull behavior, and drain timeout are configured in
`config/config.yaml`. A manifest can request less, never more.

## Install and operate

Use System Settings → Plugin Management, or the API:

| Method | Path | Purpose |
|---|---|---|
| `GET` | `/api/v1/system/admin/plugins?tenant_id=…` | Catalog and workspace instances. |
| `POST` | `/api/v1/system/admin/plugins/install` | Install immutable catalog and optionally create instance. |
| `PUT` | `/api/v1/system/admin/plugins/{id}/config?tenant_id=…` | Replace non-secret runtime config and roll candidate. |
| `POST` | `…/{id}/start`, `…/{id}/stop` | Lifecycle. |
| `GET` | `…/{id}/health`, `…/{id}/events` | Health/metrics and append-only history. |
| `POST` | `…/{id}/upgrade`, `…/{id}/rollback` | Health-first switch. |

Read calls require `system_plugins_read` (or manage); mutations require
`system_plugins_manage`. Interactive users must be SystemAdmin.

## Upgrade and recovery

- Install a greater semantic version to create the next immutable revision.
- Upgrade starts the target digest without removing the old binding. Traffic
  switches only after contract and health checks; old calls drain afterward.
- Rollback selects `previous_catalog_revision` and follows the same candidate path.
- On process restart, catalogs and dynamic connector metadata are hydrated.
  Runtime references are not trusted blindly; the owner node stops stale
  runtime state before starting a fresh candidate.
- OOM, stopped container, failed gRPC health, or unhealthy plugin state marks
  the instance degraded and removes its binding.

## Observability

- Plugin page: desired/observed generation, state, last health, digest, events.
- `plugin_events`: immutable instance history with a monotonic `after_id` cursor.
- Platform audit: catalog install, instance install, start, stop, config update,
  upgrade, rollback, and outcomes.
- Docker labels: `io.weknora.knoraplug=true`, instance ID, plugin ID, and
  `component=egress-proxy` on proxy containers.
- Plugin `GetMetrics`: sync counts, failures, emitted items, duration, rate-limit state.

## Troubleshooting

| Symptom | Check |
|---|---|
| `plugins_disabled` | Enable `extensions.enabled`; restart the control plane. |
| `network allowlist enforcement is unavailable` | Set a trusted `egress_proxy_image`; confirm the image exists on the runner. |
| Plugin socket timeout | Inspect container state/logs, runtime directory ownership, entrypoint, and UDS path. |
| `plugin runtime information does not match catalog` | Rebuild the image from the same manifest/schema; do not reuse a digest for changed metadata. |
| `owned by another node` | Route to the configured owner; stop/reconcile that node before controlled takeover. |
| Degraded after upgrade | Read events and candidate logs; the old digest remains active when candidate validation fails. |
| Docker unavailable in Compose | Default app containers intentionally do not receive Docker socket access. Run the trusted control plane on a dedicated host/node. |

Before removing orphaned objects, resolve exact WeKnora ownership labels with
read-only `docker ps --filter label=io.weknora.knoraplug=true` and
`docker network ls --filter label=io.weknora.knoraplug=true`. Never delete
unlabelled resources as part of KnoraPlug cleanup.
