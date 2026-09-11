#!/usr/bin/env python3
"""Real index rebuild and Wiki A/B, using production factories and DB ledgers.

This program performs model calls only with --execute. All three embedding
arms share the same fixed corpus/model, with a fresh experimental namespace.
"""
import argparse
import json
import os
from pathlib import Path
import subprocess
import urllib.request
import uuid

from datasets import canonical, digest
from suite import ROOT, binary, command, read


def api(path):
    host = os.environ["WEKNORA_HOST"].rstrip("/")
    request = urllib.request.Request(host + "/api/v1/evaluation/" + path,
                                    headers={"X-API-Key": os.environ["WEKNORA_API_KEY"]})
    with urllib.request.urlopen(request, timeout=60) as response:
        payload = json.load(response)
    return payload.get("data", payload)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--config", type=Path, required=True, help="Prepared JSON-compatible benchmark.yaml")
    p.add_argument("--output", type=Path, required=True)
    p.add_argument("--execute", action="store_true")
    p.add_argument("--allow-paid", action="store_true")
    p.add_argument("--budget", type=Path)
    p.add_argument("--campaign", type=Path)
    p.add_argument("--wiki-budget", type=Path, help="Separate reviewed Wiki ceiling, including its output token limit")
    p.add_argument("--wiki", action="store_true")
    args = p.parse_args()
    if not args.execute:
        p.error("--execute is required: this is a real model experiment")
    if args.output.exists():
        p.error("use a new output directory")
    config = read(args.config)
    if config.get('corpusScope') == 'case':
        p.error('index rebuild A/B requires a pooled corpus; use CMRC, Hotpot or retrieval bundles')
    budget = read(args.budget) if args.budget else config["budget"]
    budget["allowPaid"] = args.allow_paid
    if args.allow_paid and (not args.budget or not args.campaign):
        p.error("remote calls require an explicitly reviewed --budget and existing --campaign")
    if args.allow_paid and args.wiki and not args.wiki_budget:
        p.error("Wiki requires a separate --wiki-budget")
    cli = binary()
    args.output.mkdir(parents=True)
    namespace = "ab-" + str(uuid.uuid4())
    results = []
    for arm in ["disabled", "cold", "warm"]:
        # No result fixtures: every value is obtained from the live API.
        config.update(budget=budget, embeddingCacheNamespace=namespace, embeddingCacheBypass=(arm == "disabled"))
        target = args.config.parent / f"benchmark.{namespace}.{arm}.yaml"
        target.write_bytes(canonical(config))
        out = args.output / arm
        if args.allow_paid:
            from campaign import reserve
            allocation = reserve(args.campaign, "embedding-cache", str(out.resolve()), budget)
            (args.output / f"{arm}.allocation.json").write_bytes(canonical(allocation))
        code = command([cli, "eval", "run", "--config", target, "--wait", "--output", out], log=args.output / f"{arm}.log")
        detail = read(out / "run.json") if (out / "run.json").exists() else {}
        if code not in (0, 1) or detail.get("run", {}).get("status") != "succeeded":
            raise RuntimeError(f"{arm} failed; partial artifacts retained")
        from collect import collect
        collect(detail["run"]["id"], out / "evidence")
        rows = [json.loads(line) for line in (out / "evidence/model-call-ledger.jsonl").read_text(encoding="utf-8").splitlines()]
        # Rebuild measurement excludes question embedding; indexing calls have no case_id.
        rows = [r for r in rows if not r.get("case_id")]
        (out / "embedding-ledger.json").write_bytes(canonical(rows))
        if not rows or any("provider_requests" not in r for r in rows):
            raise ValueError("missing provider request evidence; incompatible server or incomplete ledger")
        results.append({"arm": arm, "run_id": detail["run"]["id"],
                        "provider_requests": sum(r["provider_requests"] for r in rows),
                        "logical_calls": len(rows), "cache_hits": sum(r["app_cache_hits"] for r in rows),
                        "cache_misses": sum(r["app_cache_misses"] for r in rows),
                        "duration_ms": sum(r["duration_ms"] for r in rows),
                        "cost": [{"nanos": r["estimated_cost_nanos"], "currency": r.get("currency"),
                                  "status": r.get("cost_status")} for r in rows]})
    baseline, warm = results[0]["provider_requests"], results[-1]["provider_requests"]
    report = {"status": "measured", "namespace": namespace, "arms": results,
              "warm_provider_request_reduction": 1-warm/baseline if baseline else None,
              "measurement": "production embedder sub-batch invocations; provider-internal retries excluded",
              "config_sha256": digest(args.config.read_bytes()), "single_process_required": True}
    (args.output / "embedding-ab.json").write_bytes(canonical(report))
    if args.wiki:
        # Renderer uses frozen legacy and production stable templates.
        rendered = subprocess.check_output([os.environ.get("WEKNORA_GO_BIN", "go"), "run", "./evaldata/wiki-prompt-cache", "--model", config["generation"]["modelRef"]], cwd=ROOT)
        request = json.loads(rendered)
        request["experiment_id"] = str(uuid.uuid4())
        mapping = {"allowPaid": "allow_paid", "maxCalls": "max_calls", "maxCostNanos": "max_cost_nanos",
                   "perCallCostNanos": "per_call_cost_nanos", "maxInputBytes": "max_input_bytes",
                   "maxOutputTokens": "max_output_tokens", "currency": "currency"}
        wiki_budget = read(args.wiki_budget) if args.wiki_budget else dict(budget)
        wiki_budget["allowPaid"] = args.allow_paid
        if wiki_budget["maxOutputTokens"] < request["max_tokens"]:
            raise ValueError("Wiki output limit exceeds its reviewed budget")
        request["budget"] = {mapping[k]: v for k, v in wiki_budget.items()}
        path = args.output / "wiki-request.json"
        path.write_bytes(canonical(request))
        if args.allow_paid:
            from campaign import reserve
            allocation = reserve(args.campaign, "wiki-cache", str(path.resolve()), wiki_budget)
            (args.output / "wiki.allocation.json").write_bytes(canonical(allocation))
        code = command([cli, "eval", "wiki-cache-ab", "--request", path, "--output", args.output / "wiki-ab.json"], log=args.output / "wiki.log")
        # The pre-recorded ID also locates usage after an HTTP failure; never
        # repeat an ambiguous experiment or refund its campaign allocation.
        from collect import collect_ledger
        evidence = args.output / "wiki-evidence"
        evidence.mkdir()
        collect_ledger(request["experiment_id"], evidence)
        return code
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
