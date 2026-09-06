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
import urllib.parse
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


def ledger(run_id):
    rows, offset = [], 0
    while True:
        result = api("model-calls?" + urllib.parse.urlencode({"run_id": run_id, "call_type": "embedding", "limit": 200, "offset": offset}))
        page = result if isinstance(result, list) else result.get("items", [])
        rows.extend(page)
        if len(page) < 200:
            return rows
        offset += len(page)


def main():
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--config", type=Path, required=True, help="Prepared JSON-compatible benchmark.yaml")
    p.add_argument("--output", type=Path, required=True)
    p.add_argument("--execute", action="store_true")
    p.add_argument("--allow-paid", action="store_true")
    p.add_argument("--budget", type=Path)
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
    if args.allow_paid and not args.budget:
        p.error("paid calls require an explicitly reviewed --budget")
    cli = binary()
    args.output.mkdir(parents=True)
    namespace = "ab-" + str(uuid.uuid4())
    results = []
    for arm in ["disabled", "cold", "warm"]:
        # No result fixtures: every value is obtained from the live API.
        config.update(budget=budget, embeddingCacheNamespace=namespace, embeddingCacheBypass=(arm == "disabled"))
        config["thresholds"] = {"recall": {"min": 0, "comparator": "higher_is_better"}}
        config.pop("compare", None)
        target = args.config.parent / f"benchmark.{namespace}.{arm}.yaml"
        target.write_bytes(canonical(config))
        out = args.output / arm
        code = command([cli, "eval", "run", "--config", target, "--wait", "--output", out], log=args.output / f"{arm}.log")
        if code:
            raise RuntimeError(f"{arm} failed; partial artifacts retained")
        detail = read(out / "run.json")
        rows = ledger(detail["run"]["id"])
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
        rendered = subprocess.check_output(["go", "run", "./evaldata/wiki-prompt-cache", "--model", config["generation"]["modelRef"]], cwd=ROOT)
        request = json.loads(rendered)
        mapping = {"allowPaid": "allow_paid", "maxCalls": "max_calls", "maxCostNanos": "max_cost_nanos",
                   "perCallCostNanos": "per_call_cost_nanos", "maxInputBytes": "max_input_bytes",
                   "maxOutputTokens": "max_output_tokens", "currency": "currency"}
        request["budget"] = {mapping[k]: v for k, v in budget.items()}
        path = args.output / "wiki-request.json"
        path.write_bytes(canonical(request))
        return command([cli, "eval", "wiki-cache-ab", "--request", path, "--output", args.output / "wiki-ab.json"], log=args.output / "wiki.log")
    return 0


if __name__ == "__main__":
    raise SystemExit(main())
