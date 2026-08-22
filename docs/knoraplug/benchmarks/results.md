# KnoraPlug microbenchmarks

Measured 2026-08-22 on Apple M4 Pro (`darwin/arm64`, Go 1.26), five runs:

| Benchmark | Representative result | Allocations |
|---|---:|---:|
| Parse + validate a complete manifest | 55.6 µs/op | ~49.6 KiB, 735 allocs/op |
| Parallel connector registry lookup | 126 ns/op | 0 B, 0 allocs/op |
| Snapshot/sort 16 connector metadata rows | 1.48 µs/op | 2.7 KiB, 20 allocs/op |

Reproduce from the repository root:

```bash
LOG_FORMAT='' go test ./internal/extension ./internal/datasource \
  -run '^$' \
  -bench 'Benchmark(ParseAndValidateManifest|ConnectorRegistry)' \
  -benchmem -count=5
```

These are control-plane microbenchmarks, not end-to-end sync throughput claims.
OCI startup and source API latency dominate normal plugin operation. Results
should be compared only on the same machine/toolchain; the committed acceptance
claim is bounded behavior and no-allocation concurrent lookup, not a universal
latency SLA.
