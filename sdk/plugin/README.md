# KnoraPlug Go SDK

`sdk/plugin` is the public, process-out helper layer for third-party KnoraPlug
implementations. It imports only the versioned API package (`api/plugin/v1`),
never any `internal/` package.

The SDK provides:

- a protected Unix-domain-socket gRPC server (`Serve` / `NewServer`);
- a call-scoped `HostService` client that resolves opaque secret handles once,
  caches them only in memory, and zeroes owned buffers on `Close`;
- `SyncEmitter`, which owns strictly increasing item sequences and emits only
  checkpoints aligned with successfully sent items.

Every plugin should also run the reusable contract harness in
`sdk/plugin/contracttest`. See `examples/weknora-plugin-github` for a complete
standalone module.
