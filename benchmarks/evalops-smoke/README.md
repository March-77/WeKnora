# EvalOps smoke benchmark

This public three-case fixture exercises retrieval, answer, latency, cost, and gate evidence without containing credentials or private data.

Before running it, replace the two `REPLACE_WITH_*_MODEL_ID` values with model IDs configured in the target tenant. Then run the canonical entry point from the repository root:

```bash
weknora eval run \
  --config benchmarks/evalops-smoke/benchmark.yaml \
  --wait \
  --output artifacts/evalops-smoke
```

To prove the regression path, keep the successful run ID and run the deliberately restricted retrieval variant against it:

```bash
weknora eval run \
  --config benchmarks/evalops-smoke/benchmark.degraded.yaml \
  --baseline "$BASELINE_RUN_ID" \
  --wait \
  --output artifacts/evalops-degraded
```

The degraded fixture disables keyword retrieval, limits vector retrieval to one item, and raises its threshold. Its purpose is to exercise a red quality gate; the exact metric values remain provider- and model-dependent. In CI, use a fixed embedding/chat model and preserve both artifact directories.

The CLI verifies both committed SHA-256 values before contacting the server, rejects paths escaping this directory, and writes JSON, JSONL, JUnit XML, Markdown, resolved configuration, provenance, and a checksum manifest even when the gate fails.
