# Plugin development guide

## 1. Start a standalone module

Keep the plugin in its own repository/module. It may import only:

```go
import (
    pluginv1 "github.com/Tencent/WeKnora/api/plugin/v1"
    pluginsdk "github.com/Tencent/WeKnora/sdk/plugin"
    "github.com/Tencent/WeKnora/sdk/plugin/contracttest"
)
```

Implement `pluginv1.PluginServiceServer`, normally by embedding
`pluginv1.UnimplementedPluginServiceServer`. Serve the private socket with
`pluginsdk.Serve(ctx, service)`; do not bind a TCP management port.

## 2. Implement the lifecycle and schema

- `GetInfo` must be deterministic and exactly match `plugin.yaml` and the
  installed JSON Schema.
- `ValidateConfig` returns field violations and may perform bounded connectivity checks.
- `Start` receives only non-secret runtime config and a fixed state path.
- `Health` must not claim healthy until sync calls can be served.
- `Stop` should be idempotent.

Use `pluginsdk.HostClient.NewEnvelope` in config-bearing calls. Resolve a named
secret once, close the envelope on every path, and never convert secret bytes to
long-lived strings unless the downstream library requires it.

## 3. Stream safely

Create a `pluginsdk.SyncEmitter`. Emit items in deterministic order and emit a
checkpoint only after every preceding `Send` succeeded. A failed send returns
immediately without advancing the local cursor. Cursors should be versioned and
bind source identity (for example owner/repository/ref) so they cannot be reused
against another source.

Support both `FullSync` and `IncrementalSync`. Tombstones use `is_deleted=true`
and the original stable `external_id`.

## 4. Run the contract harness

```go
func TestContract(t *testing.T) {
    contracttest.Run(t, service, contracttest.Options{
        ExpectedInfo: expectedInfo,
        ValidConfigJSON: validConfig,
        InvalidConfigJSON: invalidConfig,
        FullSyncRequest: fullRequest,
        IncrementalSyncRequest: incrementalRequest,
    })
}
```

The harness validates identity/schema, valid and invalid config, start/health,
metrics, both streams, item sequencing, final checkpoint coverage, and stop.

```bash
go test ./... -count=1
go test -race ./... -count=1
```

## 5. Package and install

Use a minimal image with a non-root user and no shell where practical. Push a
release tag, resolve the immutable registry digest, and put that digest in the
manifest. Declare only exact network hosts, state paths, secret names, and the
smallest resource request.

Submit `plugin.yaml` and the referenced schema to the SystemAdmin install API.
After installation, `/api/v1/datasource/types` exposes the live connector with
`available`, `config_schema`, `secret_fields`, and capabilities. Workspace
credentials remain in the ordinary encrypted datasource configuration; they
are converted to call-scoped handles at invocation time.

## Checklist

- No `internal/` imports.
- No TCP listener, Docker socket, repository mount, or secret in manifest/config/logs.
- Image and trusted dependencies pinned.
- Full/incremental/deletion behavior tested.
- Retry/backoff bounded and context-aware.
- Item/output size validated before emission.
- Cursor emitted only after successful items.
- Contract and race tests pass.

The GitHub module under `examples/weknora-plugin-github` is a copyable template,
including Dockerfile, manifest, schema, contract test, incremental fixture, and README.
