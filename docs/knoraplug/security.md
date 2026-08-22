# Security model

## Trust boundaries

Plugin authors, plugin images, responses, schemas, and resource contents are
untrusted. WeKnora's control plane, database encryption, Docker daemon, and the
KnoraPlug egress proxy are trusted. Installing a plugin is therefore restricted
to a SystemAdmin or platform API key with `system_plugins_manage`.

## Enforced controls

| Threat | Enforcement |
|---|---|
| Mutable/surprise image | Manifest accepts an OCI digest reference only; runtime `GetInfo` must match the immutable catalog. |
| Host takeover | Non-root UID/GID, read-only root, `cap-drop ALL`, `no-new-privileges`, no Docker socket, no repository mount. |
| Filesystem escape | Only a dedicated per-instance state directory may be mounted, read-only or read-write as declared. |
| Raw network bypass | `network:none`, or a per-instance Docker `--internal` network with no public route. |
| Allowlist bypass | The trusted proxy is the only dual-network member. It exact-matches FQDN, permits HTTP/80 and CONNECT/443 only, resolves each connection, dials the selected IP directly, and rejects private, link-local, reserved, or mixed DNS answers. |
| Secret persistence/replay | Credentials stay host-side; opaque handles are random, single-use, TTL-bound, call-bound, and instance-bound. SDK buffers are zeroed. |
| Resource exhaustion | Docker CPU, memory, PID and read-only limits; per-RPC deadlines; gRPC/message/frame/item/cursor/cumulative output bounds. |
| Cursor corruption | Strict sequence and host-accepted `through_sequence`; no cursor commit after an item failure. |
| Cross-workspace use | Instance and binding keys include workspace ID; repository operations require workspace scope. |
| Unsafe management | SystemAdmin guard, narrow read/manage API-key capabilities, append-only plugin events and platform audit actions. |

Setting `HTTP_PROXY` alone is not considered isolation. The proxy design is
safe because the plugin's internal network has no other egress path; a raw
socket can reach only containers attached to that private network.

## Parser and schema hardening

Manifest decoding rejects oversized, deeply nested, alias-expanded,
multi-document, and unknown-field YAML. JSON Schema is size-bounded and cannot
resolve remote references. OCI names use the distribution reference parser,
not a permissive regular expression.

## Executable adversarial evidence

`internal/extension/testdata/malicious-plugin` intentionally:

- opens a raw TCP connection to `1.1.1.1:443`;
- reads `/etc/shadow` and writes `/knoraplug-escape`;
- ignores a canceled sync for five seconds;
- touches 256 MiB in a container capped at 32 MiB;
- in allowlist mode reaches `api.github.com` through the proxy and requests
  undeclared `example.com`.

The `docker_integration` test asserts network/file attempts fail, the client
deadline fires, Docker records OOM kill, the declared host succeeds, and the
undeclared host receives a denial. It runs on Linux in
`.github/workflows/knoraplug.yml`; macOS is a development client, not the hard
isolation target.

## Residual risks and operational rules

- The trusted control plane's Docker access is equivalent to host privilege.
  Run it on a dedicated node and never expose the daemon to plugin containers.
- Verify and pin the trusted proxy image itself in production. Image signature
  and SBOM verification are suitable follow-on supply-chain gates.
- This release requires one nominated active KnoraPlug runner per shared DB.
- Proxy denial telemetry is visible in proxy/container logs; lifecycle and
  permission policy are recorded in plugin/platform audit records. Kernel-level
  per-packet audit for `network:none` is deployment-specific and not claimed.
