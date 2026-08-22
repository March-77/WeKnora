# Manifest reference

KnoraPlug v1alpha1 accepts one UTF-8 YAML document, at most 1 MiB. Unknown
fields, anchors, aliases, multiple documents, more than 10,000 YAML nodes, or
nesting deeper than 64 are rejected before typed decoding.

```yaml
apiVersion: weknora.io/plugin/v1alpha1
kind: DatasourcePlugin
metadata:
  id: io.example.repository
  name: Repository Datasource
  version: 1.0.0
  description: Incremental repository sync
spec:
  protocol: grpc
  image: ghcr.io/example/repository@sha256:<64 lowercase hex chars>
  entrypoint: /plugin
  connector:
    type: repository_plugin
    authType: token
    capabilities: [incremental, deletion_sync]
  compatibility:
    weknora: ">=0.7.0 <0.9.0"
  permissions:
    network:
      mode: allowlist
      hosts: [api.example.com]
    filesystem:
      read: [/workspace/state]
      write: [/workspace/state]
    secrets: [token]
  resources:
    cpu: "0.5"
    memory: 256MiB
    timeout: 60s
    pids: 64
    outputBytes: 16777216
  configSchema: config.schema.json
  capabilities: [incremental, deletion_sync]
```

## Rules

| Field | Rule |
|---|---|
| `apiVersion` | Exactly `weknora.io/plugin/v1alpha1`. |
| `kind` | Exactly `DatasourcePlugin` in this release. |
| `metadata.id` | Lowercase reverse-DNS ID, maximum 128 characters. |
| `metadata.version` | Stable semantic version; prereleases are rejected. New catalog revisions must increase it. |
| `spec.image` | Valid normalized OCI reference with a `sha256` digest. Mutable tags alone are rejected. |
| `spec.entrypoint` | Optional absolute container path. It never controls host mounts. |
| `connector.type` | `^[a-z][a-z0-9_]{1,49}$`; one plugin owns a type. |
| `compatibility.weknora` | Exact version or whitespace-separated comparisons such as `>=0.7.0 <0.9.0`. |
| `network.mode` | `none` or `allowlist`. `none` forbids hosts; `allowlist` requires at least one. |
| `network.hosts` | Exact ASCII FQDN only. Wildcards, IP literals, paths, ports, private names, and duplicates are rejected. |
| filesystem paths | Only clean absolute paths inside `/workspace/state`. No repository, host root, or Docker socket mount can be declared. |
| `secrets` | Lowercase snake-case names. Matching keys are recursively forbidden in persisted instance config. |
| resources | Positive values within operator ceilings; defaults are applied to PIDs/output when omitted. |
| `configSchema` | Clean relative `.json` package path. The submitted schema is separately bounded to 2 MiB. |

The JSON Schema must be Draft 2020-12-compatible, parse and resolve locally,
and may not fetch external references. At runtime, `GetInfo.config_schema_json`
must be structurally identical to the installed schema.

See the tested production example at
[`examples/weknora-plugin-github/plugin.yaml`](../../examples/weknora-plugin-github/plugin.yaml).
