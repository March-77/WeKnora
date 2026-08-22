# Wiki prompt-cache A/B fixture

The exact legacy monolithic template is the `WikiPageModifyPrompt` constant at Git revision `6fb85810^`. The candidate is the current `WikiPageModifySystemPrompt` plus `WikiPageModifyUserPrompt` stable-prefix split.

`main.go` deterministically renders the frozen legacy template and current split template over the same three-page fixture. Generate a strict API request and run it with the public CLI:

```bash
go run ./evaldata/wiki-prompt-cache --model "$MODEL_ID" --repetitions 3 >/tmp/wiki-cache-ab.json
(cd cli && go run . eval wiki-cache-ab --request /tmp/wiki-cache-ab.json --output ../artifacts/wiki-cache-ab.json)
```

The Go harness in `internal/evalops/wikiab` sends both variants through `ChatStream`, alternates order by case and repetition, measures end-to-end latency and TTFT, and accepts only provider-reported cache status/tokens as cache evidence. If a provider omits usage, the result is explicitly `inconclusive`; latency is never relabeled as a cache hit. The raw report includes an input fingerprint, model, time window, price identity, total calls, per-case measurements, and unique prefix counts.

Use the same model, temperature, seed, shared context, page set, repetition count, and deterministic alternating order for both variants. Run at least one cold and one warm repetition. Store raw JSON reports beside acceptance artifacts; never store credentials or full source documents in the model-call ledger. The request contains rendered prompts and should be treated as benchmark data, while the ledger remains payload-free.
