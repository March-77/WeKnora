# WeKnora GitHub datasource plugin

This directory is a standalone Go module and can be copied to a separate
repository unchanged. Its runtime imports only WeKnora's public
`api/plugin/v1` and `sdk/plugin` packages—never `internal/` code.

## What it proves

- process-out gRPC over a private Unix socket;
- token access only through a call-scoped `HostService` opaque handle;
- an OCI image pinned by digest and compatible with a read-only, non-root,
  capability-free container;
- exact `api.github.com` egress declaration;
- full and incremental tree walking keyed by immutable Git tree/blob SHA;
- ETag conditional tree requests, GitHub rate-limit retry/backoff, tombstones,
  and a final checkpoint emitted only after every item send succeeds.

The test fixture performs the acceptance sequence directly: the first sync
contains ten files; one file is changed; the second sync fetches and emits
exactly one blob. Separate tests cover deletion, 304 no-op, rate limiting,
secret zeroing, the public contract harness, and checkpoint suppression after
an item-delivery failure.

```bash
go test ./... -count=1
go test -race ./... -count=1
```

## Build and install

Build and push the image from this directory, obtain its registry digest, then
replace only `spec.image` in a copy of `plugin.yaml`:

```bash
docker build -t ghcr.io/your-org/weknora-plugin-github:1.0.0 .
docker push ghcr.io/your-org/weknora-plugin-github:1.0.0
docker buildx imagetools inspect ghcr.io/your-org/weknora-plugin-github:1.0.0
```

The installation manifest must contain
`ghcr.io/your-org/weknora-plugin-github@sha256:<64 hex chars>`; mutable tags
are rejected. Enable KnoraPlug (`WEKNORA_EXTENSIONS_ENABLED=true`) on a host
with the trusted runner, then submit the manifest and JSON Schema through
`POST /api/v1/system/admin/plugins/install`. The caller must be a SystemAdmin
or a platform API key with `system_plugins_manage`.

The datasource settings are:

```json
{
  "type": "github_plugin",
  "settings": {
    "owner": "Tencent",
    "repository": "WeKnora",
    "ref": "main"
  },
  "credentials": {
    "token": "stored by WeKnora, never sent in config_json"
  }
}
```

The default manifest requests allowlisted egress. A deployment without the
trusted egress sidecar rejects startup (fail closed); it never falls back to
ordinary Docker networking or an `HTTP_PROXY`-only pseudo-sandbox.
