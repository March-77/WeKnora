# KnoraPlug

KnoraPlug is WeKnora's trusted, process-out datasource extension framework. A
third-party repository ships a versioned `plugin.yaml`, JSON Schema, and
digest-pinned OCI image; the host installs it without compiling third-party
code into WeKnora.

![KnoraPlug architecture](assets/knoraplug-architecture.png)

## Deliverables

- [Architecture](architecture.md): boundaries, lifecycle, persistence, and data flow.
- [Manifest reference](manifest-reference.md): every `plugin.yaml` field and validation rule.
- [Protocol](protocol.md): public gRPC contract, secret handles, and checkpoint invariants.
- [Security model](security.md): threat model and executable isolation controls.
- [Operations](operations.md): enabling, upgrading, recovery, and troubleshooting.
- [Plugin development](plugin-development.md): SDK and contract-harness workflow.
- [GitHub demo](github-demo.md): install and 10 → 1 incremental acceptance flow.
- [Acceptance matrix](acceptance-matrix.md): requirement-to-test evidence.
- [Demo runbook](demo/runbook.md): a five-minute repeatable presentation.
- [Benchmark results](benchmarks/results.md): reproducible local measurements.

The public author surface is limited to `api/plugin/v1` and `sdk/plugin`.
Third-party modules must not import any WeKnora `internal/` package.

## Quick verification

```bash
LOG_FORMAT='' go test ./api/plugin/... ./sdk/plugin/... ./internal/extension ./internal/datasource ./internal/application/repository
(cd examples/weknora-plugin-github && go test -race ./... -count=1)
```

Linux Docker enforcement is exercised by `.github/workflows/knoraplug.yml`.
The workflow builds and runs the malicious fixture under real container
network, filesystem, timeout, and memory controls.
