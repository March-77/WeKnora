# KnoraPlug acceptance matrix

Status legend: **PASS** means implemented with an automated assertion or a
reproducible command. Linux container rows run in the KnoraPlug CI workflow;
they were also executed successfully on 2026-08-22 in a Linux acceptance
container backed by Colima's native VM filesystem. Direct macOS/virtiofs UDS
behavior is not presented as isolation evidence.

## Official / proposal requirements

| Requirement | Status | Automated evidence | Reproduce / inspect |
|---|---|---|---|
| External repository, zero main-source edit to add GitHub behavior | **PASS** | GitHub example is a standalone nested module; public-import contract test | `(cd examples/weknora-plugin-github && go test ./... -count=1)`; `rg 'internal/' examples/weknora-plugin-github --glob '*.go'` returns no imports |
| Versioned datasource plugin contract | **PASS** | Generated protobuf, SDK tests, full reusable harness | `go test ./api/plugin/... ./sdk/plugin/... -count=1` |
| Full and incremental streaming with atomic checkpoint | **PASS** | Adapter sequence/output tests, emitter tests, send-failure test | `go test ./internal/extension ./sdk/plugin/... -count=1`; `TestSyncFailureNeverEmitsCheckpoint` |
| Manifest/schema validation and immutable OCI image | **PASS** | alias/multidoc/depth/size/unknown field, semver, digest, permission/resource/schema cases | `go test ./internal/extension -run 'Test(Parse|Manifest|ValidateConfigSchema)' -count=1` |
| Install/discovery/dynamic connector metadata | **PASS** | Manager install/idempotency/hydration and registry metadata deep-copy tests | `go test ./internal/extension ./internal/datasource -count=1`; `GET /api/v1/datasource/types` returns schema + secret descriptors |
| Start/stop/health/metrics state machine | **PASS** | SQLite-backed manager + bufconn runtime tests | `go test ./internal/extension -run TestManagerStartHealthTenantBindingAndStop -count=1` |
| Health-first hot upgrade and rollback | **PASS** | Candidate mismatch/failure preserves old binding; reference-counted drain | `go test ./internal/extension -run 'TestManager(Upgrade|Rolling)' -count=1` |
| Workspace isolation | **PASS** | binding and repository queries include workspace ID; foreign workspace lookup fails | `TestManagerStartHealthTenantBindingAndStop`; repository tenant-scope tests |
| Secrets never in manifest/catalog/API/PluginService config | **PASS** | recursive secret rejection, handle binding/replay/TTL, DTO redaction, SDK zeroing | `go test ./internal/extension ./internal/handler ./sdk/plugin/... -count=1` |
| `network:none` is truly blocked | **PASS** | Malicious OCI fixture opens raw `1.1.1.1:443`; Linux integration asserts failure and Docker network `none` | `.github/workflows/knoraplug.yml`; `TestDockerRuntimeBlocksMaliciousPlugin` |
| Exact host allowlist with raw-socket bypass blocked | **PASS** | Internal-only network + dual-network trusted proxy; GitHub succeeds, example.com denied, raw socket fails | `TestDockerAllowlistPermitsOnlyDeclaredHost`; proxy DNS/private/mixed-answer unit tests |
| Filesystem escape blocked | **PASS** | Fixture reads `/etc/shadow`, writes root; read-only scratch runtime asserts both fail | `TestDockerRuntimeBlocksMaliciousPlugin` |
| Memory and timeout blocked | **PASS** | 32 MiB fixture touches 256 MiB and is OOM-killed; ignored cancellation still returns client deadline | `TestDockerRuntimeBlocksMaliciousPlugin` |
| Non-root/cap-drop/read-only/PID/CPU/output controls | **PASS** | Exact Docker argv and host-side stream bounds asserted | `TestDockerRunnerBuildsHardenedNetworkNoneCommand`; adapter tests |
| GitHub 10 files → modify 1 → process only 1 | **PASS** | Deterministic API fixture asserts 10 then one fetch/emission | `(cd examples/weknora-plugin-github && go test -run TestIncrementalSyncFetchesTenThenOnlyOneChangedBlob -count=1)` |
| GitHub deletion, ETag and rate-limit behavior | **PASS** | Tombstone/no-fetch, 304 checkpoint, bounded backoff tests | `(cd examples/weknora-plugin-github && go test ./... -count=1)` |
| Current/additive old/incompatible protocol results | **PASS** | Original-field v1alpha1 fixture starts; v2 identity is deterministically rejected without binding | `TestManagerAcceptsAdditiveV1FixtureAndRejectsIncompatibleProtocol` |
| SystemAdmin management API and page | **PASS** | Route guard/capability tests, handler redaction/error tests, Vue typecheck/i18n/build | backend tests plus `npm test`, `npm run type-check`, `npm run build` in `frontend/` |
| Immutable events and platform audit | **PASS** | event cursor/repository tests and manager lifecycle audit actions | repository/manager tests; Plugin Management event drawer and system audit page |
| PostgreSQL and SQLite migrations | **PASS** | PG `000085`, SQLite `000012`, SQLite version/schema assertion | `go test ./internal/database ./internal/application/repository -count=1` |
| Third-party developer template and ≤60-minute path | **PASS (artifact)** | SDK, contract harness, copyable GitHub module, manifest/protocol/dev docs | Follow [plugin-development.md](plugin-development.md); human time study is not fabricated |

## Test suites

```bash
# Core and race-sensitive packages
LOG_FORMAT='' go test -race ./api/plugin/... ./sdk/plugin/... ./internal/extension ./internal/datasource

# Persistence, handlers, routes, config and DI
LOG_FORMAT='' go test ./internal/application/repository ./internal/database \
  ./internal/config ./internal/handler ./internal/router ./internal/container -count=1

# Standalone external plugin
(cd examples/weknora-plugin-github && go test -race ./... -count=1)

# Frontend
(cd frontend && npm ci --no-audit --no-fund && npm test && npm run type-check && npm run build)

# Linux Docker only; use digest-pushed fixture images
KNORAPLUG_RUN_DOCKER_INTEGRATION=1 \
KNORAPLUG_MALICIOUS_IMAGE='<registry/name@sha256:digest>' \
KNORAPLUG_PROXY_IMAGE='<trusted-proxy-image>' \
go test -tags=docker_integration ./internal/extension \
  -run 'TestDocker(RuntimeBlocksMaliciousPlugin|AllowlistPermitsOnlyDeclaredHost)' -v
```

## Evidence artifacts

- Editable and exported architecture: [`assets/`](assets/).
- Linux OCI enforcement pipeline: [`.github/workflows/knoraplug.yml`](../../.github/workflows/knoraplug.yml).
- Malicious fixture: [`internal/extension/testdata/malicious-plugin`](../../internal/extension/testdata/malicious-plugin).
- GitHub fixture and counters: [`examples/weknora-plugin-github`](../../examples/weknora-plugin-github).
- Reproducible microbenchmarks: [`benchmarks/results.md`](benchmarks/results.md).
- Five-minute presentation and fallback paths: [`demo/runbook.md`](demo/runbook.md).

## Explicit non-claims

- Direct macOS/virtiofs execution is not used as the security acceptance
  platform; the recorded local run executed the test process and UDS on Linux.
- A real third-party developer 60-minute usability session has not been run;
  the reusable artifact path is complete, but no human-study result is invented.
- Distributed multi-node runtime leasing/fencing is not included. Operators use
  one nominated active runner and `node_id` ownership for this release.
- Image signing/SBOM verification and a commercial marketplace are bonus scope,
  not part of the completed datasource vertical slice.
