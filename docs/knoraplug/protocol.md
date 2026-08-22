# Public protocol

The source of truth is [`api/plugin/v1/plugin.proto`](../../api/plugin/v1/plugin.proto).
Third-party code imports this package and `sdk/plugin`; it never imports host
internals. Transport is gRPC over per-runtime Unix sockets.

## RPC surface

| RPC | Contract |
|---|---|
| `GetInfo` | Returns ID, version, kind, connector type, capabilities, API version, and exact JSON Schema. |
| `ValidateConfig` | Validates a datasource configuration and returns stable field violations. |
| `Start` / `Stop` | Changes plugin-local lifecycle state; state directory is always `/workspace/state`. |
| `Health` | Returns `healthy`/`ready` only when the instance can serve calls. |
| `ListResources` | Supports lazy resource trees. |
| `ResolveResourceAncestors` | Reveals the parent chain for selected deep resources. |
| `FullSync` | Streams a complete snapshot. |
| `IncrementalSync` | Streams from an opaque JSON cursor. |
| `GetMetrics` | Returns bounded counters/gauges; metrics are advisory. |
| `HostService.ResolveSecret` | Exchanges a single-use call-bound handle for bytes. |

Every host call has a deadline and gRPC send/receive limits. Stream frame count,
individual item size, cumulative output, cursor size, sequence, and checkpoint
shape are independently enforced by the host; a plugin cannot raise its own
limits by changing a request.

## Secret boundary

Datasource credentials remain encrypted in WeKnora. For a plugin call the host:

1. serializes only public fields (`type`, `resource_ids`, `settings`, and the
   multimodal flag) into `config_json`;
2. issues random handles bound to instance ID, call ID, name, expiry, and one use;
3. serves the private HostService UDS to that instance only;
4. invalidates handles when the call ends;
5. the SDK caches resolved bytes only for the call and zeroes owned buffers on close.

Logs, catalogs, plugin events, management DTOs, and PluginService requests never
contain secret values.

## Streaming invariants

`SyncEvent` uses a protobuf `oneof`; an event cannot be both item and checkpoint.

- Item sequences start at 1 and increase exactly by 1.
- A checkpoint includes valid bounded cursor JSON, a non-empty batch ID, and
  `through_sequence` equal to the last item durably accepted by the host.
- Checkpoints never move backwards.
- A stream must end with a checkpoint covering every emitted item.
- Progress and warnings are advisory and still count toward frame/output limits.
- Any send, ingest, validation, or checkpoint persistence error fails the sync;
  the plugin must retry from the previous committed cursor.

`sdk/plugin.SyncEmitter` owns these counters so ordinary plugin code cannot
accidentally construct an invalid sequence. `sdk/plugin/contracttest.Run`
executes discovery, validation, lifecycle, both sync modes, metrics, and every
stream invariant against any implementation.

## Compatibility

Installation checks the host semantic version against the manifest range.
Startup then checks API version, identity, version, kind, connector type,
capabilities, and schema. A mismatch is deterministic and the candidate never
receives traffic. Proto field numbers are append-only; breaking semantics
require a new API version.
