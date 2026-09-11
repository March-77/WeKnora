#!/usr/bin/env python3
"""One entry point for preparation, execution and report collection.

Preparation is offline unless --download is explicitly supplied. Tests and
models only run with their respective subcommands.
"""
from __future__ import annotations

import argparse
import json
import os
from pathlib import Path
import shutil
import subprocess
import sys
import time

from datasets import canonical, digest, prepare

ROOT = Path(__file__).resolve().parents[2]


def read(path):
    return json.loads(Path(path).read_text(encoding="utf-8"))


def command(argv, cwd=ROOT, log=None, env=None):
    if not log:
        return subprocess.run([str(x) for x in argv], cwd=cwd, env=env).returncode
    Path(log).parent.mkdir(parents=True, exist_ok=True)
    # Stream raw output to disk: long builds stay observable and Windows locale
    # decoding cannot discard the check's evidence after the command completes.
    with Path(log).open("wb") as output:
        try:
            return subprocess.run([str(x) for x in argv], cwd=cwd, env=env,
                                  stdout=output, stderr=subprocess.STDOUT).returncode
        except OSError as error:
            output.write(f"could not start command: {error}\n".encode("utf-8"))
            return 127


def config_for(manifest, profile, embedding, generation, paid=False, quality_protocol=None):
    retrieval = manifest["source_lock"]["adapter"] == "retrieval"
    metrics = ["recall", "mrr", "ndcg10", "total_latency_ms", "model_calls", "embedding_cache_hit_rate"]
    if not retrieval:
        metrics += ["answer_em", "answer_f1", "bleu1", "rouge1"]
    if manifest["source_lock"]["adapter"] == "rgb":
        metrics += ["rgb_answer_accuracy"]
    config = {"version": 1, "corpusScope": "case" if manifest["source_lock"]["adapter"] == "rgb" else "pooled", "name": manifest["dataset"] + "-" + profile["name"],
            "dataset": {"path": "dataset.jsonl", "sha256": manifest["sha256"]["dataset.jsonl"], "format": "jsonl"},
            "knowledgeBase": {"fixtures": "fixtures.jsonl", "fixtureSha256": manifest["sha256"]["fixtures.jsonl"],
                              "embeddingRef": embedding, "chunking": profile["chunking"]},
            "retrieval": profile["retrieval"],
            "generation": {"modelRef": generation, "thinking": False, "temperature": 0, "seed": profile["seed"],
                           "maxTokens": profile["max_tokens"], "promptVersion": "public-rag-v1",
                           "prompt": "Answer the question using only the supplied evidence. If evidence is insufficient, say insufficient information. Use the language of the question.",
                           "contextTemplate": "Question: {{query}}\nEvidence:\n{{contexts}}"},
            "metrics": metrics, "seed": profile["seed"],
            "budget": {**profile["budget"], "allowPaid": paid},
            "thresholds": {"recall": {"maxRegression": 0.05, "comparator": "higher_is_better"},
                           "mrr": {"maxRegression": 0.05, "comparator": "higher_is_better"}},
            "compare": {"bootstrapSamples": 10000, "confidenceLevel": 0.95, "minPairedCases": profile["minimum_pairs"],
                        "failOnInconclusive": True}}
    if quality_protocol:
        if quality_protocol != "public-quality-v2":
            raise ValueError("unsupported quality protocol")
        config.update(qualityProtocol=quality_protocol, answerScoringVersion="v2")
        config["name"] += "-" + quality_protocol
        config["compare"]["minPairedCases"] = max(24, profile["minimum_pairs"])
        if not retrieval:
            metric = "rgb_answer_accuracy" if manifest["source_lock"]["adapter"] == "rgb" else "answer_f1"
            config["thresholds"][metric] = {"maxRegression": 0.05, "comparator": "higher_is_better"}
    return config


def prepare_suite(args):
    lock = read(ROOT / "benchmarks/public/sources.lock.json")
    profile = read(ROOT / f"benchmarks/public/{args.profile}.json")
    review_path = ROOT / "benchmarks/public/cloud/license-review-2026-09-06.json"
    review = read(review_path) if review_path.exists() else {}
    if review and review["source_lock_sha256"] != digest((ROOT / "benchmarks/public/sources.lock.json").read_bytes()):
        raise ValueError("license review does not match the immutable source lock")
    selected = set(args.dataset or [x["id"] for x in lock["datasets"]])
    known = {x["id"] for x in lock["datasets"]}
    if selected - known:
        raise ValueError(f"unknown datasets: {selected-known}")
    for entry in lock["datasets"]:
        if entry["id"] not in selected:
            continue
        out = args.output / entry["id"]
        if out.exists():
            raise ValueError(f"output already exists: {out}; use a new directory to preserve evidence")
        license_review = review.get("datasets", {}).get(entry["id"], {})
        verified = license_review.get("status") == "declared" and bool(license_review.get("evidence_sha256"))
        manifest = prepare(entry, args.cache, out, profile["case_limit"], profile["seed"],
                           profile["distractors"], args.download, args.accept_unverified_license or verified,
                           source_issue_policy=args.source_issue_policy)
        if license_review:
            manifest["license_review"] = license_review
            (out / "dataset.lock.json").write_bytes(canonical(manifest))
        config = config_for(manifest, profile, args.embedding, args.generation, quality_protocol=args.quality_protocol)
        (out / "benchmark.yaml").write_bytes(canonical(config))
        print(f"prepared {entry['id']}: {manifest['cases']} cases, {manifest['corpus']} passages; no evaluation executed")


def binary():
    configured = os.environ.get("WEKNORA_BIN")
    if configured:
        return Path(configured).resolve()
    out = ROOT / "artifacts/bin" / ("weknora.exe" if os.name == "nt" else "weknora")
    out.parent.mkdir(parents=True, exist_ok=True)
    if command(["go", "build", "-o", out, "."], ROOT / "cli"):
        raise RuntimeError("CLI build failed")
    return out


def run_suite(args):
    smoke = getattr(args, "smoke_only", False)
    if sum([bool(args.establish_baseline), bool(args.baselines), smoke]) != 1:
        raise ValueError("choose exactly one of --smoke-only, --establish-baseline or --baselines")
    if args.allow_paid and (not args.budget or not args.campaign or not args.stage):
        raise ValueError("paid suite requires --budget, --campaign and --stage with explicit cumulative authorization")
    authorization = read(args.campaign) if args.allow_paid else None
    if authorization is not None and authorization.get("authorized") is not True:
        raise ValueError("campaign budget has no explicit authorization")
    cli = binary()
    baseline = read(args.baselines) if args.baselines else {}
    configs = sorted(args.input.glob("*/benchmark.yaml"))
    if not configs:
        raise ValueError("no prepared bundles")
    if args.allow_paid:
        locked_ids = {d["id"] for d in read(ROOT / "benchmarks/public/sources.lock.json")["datasets"]}
        if {p.parent.name for p in configs} != locked_ids:
            raise ValueError("cloud stages require all ten locked entries; unresolved entries remain pending")
    results, failure = [], False
    for path in configs:
        config = read(path)
        dataset = path.parent.name
        if not smoke and not args.establish_baseline and dataset not in baseline:
            raise ValueError(f"missing baseline for {dataset}; initial baseline creation must be explicit")
        out = args.output / dataset
        if out.exists():
            raise ValueError(f"refusing to overwrite {out}; recover the run from its receipt")
        config["budget"]["allowPaid"] = args.allow_paid
        if args.allow_paid:
            if args.budget is None:
                raise ValueError("--allow-paid also requires --budget with reviewed currency/per-call ceilings")
            planned = read(args.budget)
            config["budget"] = {**planned.get("default", planned), **planned.get("datasets", {}).get(dataset, {}), "allowPaid": True}
        # Keep paths relative to the original immutable bundle.
        resolved = path.parent / "benchmark.execution.yaml"
        if resolved.exists():
            raise ValueError(f"execution config already exists: {resolved}")
        resolved.write_bytes(canonical(config))
        argv = [cli, "eval", "run", "--config", resolved, "--wait", "--timeout", args.timeout,
                "--output", out, "--format", "json"]
        if dataset in baseline:
            argv += ["--baseline", baseline[dataset]["run_id"]]
        if args.allow_paid:
            from campaign import reserve
            allocation = reserve(args.campaign, args.stage, str(out.resolve()), config["budget"])
            args.output.mkdir(parents=True, exist_ok=True)
            (args.output / f"{dataset}.allocation.json").write_bytes(canonical(allocation))
        started = time.time()
        code = command(argv, log=args.output / f"{dataset}.log")
        detail = read(out / "run.json") if (out / "run.json").exists() else {}
        run = detail.get("run", detail)
        expected_commit = os.environ.get("WEKNORA_CODE_COMMIT")
        if expected_commit and run.get("code_commit") != expected_commit:
            code = 2
            failure = True
            print(f"{dataset}: server run code_commit does not match checkout", file=sys.stderr)
        row = {"dataset": dataset, "language": read(path.parent / "dataset.lock.json")["language"],
               "run_id": run.get("id"), "exit_code": code, "wall_seconds": time.time()-started,
               "status": run.get("status", "not_created"), "gate": detail.get("gate", {}),
               "metrics": detail.get("metrics", []), "protocol": read(path.parent / "dataset.lock.json")["protocol"]}
        chain_errors = []
        if run.get("status") in ["succeeded", "failed", "cancelled"]:
            from collect import collect
            details = collect(run["id"], out / "evidence")
            if smoke:
                chain_errors = smoke_chain_errors(details)
                row["chain_errors"] = chain_errors
        results.append(row)
        # Baseline runs with only relative thresholds are intentionally inconclusive.
        rules = detail.get('gate', {}).get('rules') or detail.get('gate', {}).get('metrics') or []
        missing_baseline_only = bool(rules) and all(r.get('status') == 'pass' or
            (r.get('status') == 'inconclusive' and 'paired baseline observations are unavailable' in r.get('reason', '')
             and 'incomplete' not in r.get('reason', '')) for r in rules)
        accepted = args.establish_baseline and row["status"] == "succeeded" and code != 0 and detail.get("gate", {}).get("status") == "inconclusive" and bool(detail.get("metrics")) and missing_baseline_only
        smoke_completed = smoke and row["status"] == "succeeded" and detail.get("gate", {}).get("status") in ["pass", "inconclusive"] and bool(detail.get("metrics"))
        failure |= bool(chain_errors) or row["status"] != "succeeded" or (code != 0 and not accepted and not smoke_completed)
        row["smoke_only"] = smoke
        row["chain_review_required"] = smoke_completed
        args.output.mkdir(parents=True, exist_ok=True)
        (args.output / "suite.partial.json").write_bytes(canonical({"results": results, "failure": failure}))
        if accepted:
            row["baseline_review_required"] = True
        shutil.copy2(path.parent / "dataset.lock.json", out / "dataset.lock.json") if out.exists() else None
        if smoke and failure:
            break
    args.output.mkdir(parents=True, exist_ok=True)
    (args.output / "suite.json").write_bytes(canonical({"results": results, "passed": None if args.establish_baseline or smoke else not failure}))
    render_report(results, args.output)
    proposed = {r["dataset"]: {"run_id": r["run_id"], "status": r["status"]} for r in results
                if r.get("baseline_review_required") or (r["status"] == "succeeded" and r["gate"].get("status") == "pass")}
    if args.establish_baseline and not failure and len(proposed) == len(configs):
        (args.output / "baseline.candidate.json").write_bytes(canonical(proposed))
    return int(failure)


def smoke_chain_errors(details):
    """Check execution evidence independently of quality scores or gate status."""
    errors = []
    for detail in details:
        case, calls = detail["case"], detail.get("calls", [])
        embeddings = [c for c in calls if c.get("call_type") == "embedding"]
        if not embeddings or any(c.get("input_bytes", 0) <= 0 for c in embeddings):
            errors.append({"case_key": case["case_key"], "reason": "missing or empty retrieval embedding input"})
        if case.get("input_snapshot", {}).get("task") != "retrieval" and not any(
            c.get("call_type") == "chat" and c.get("provider_requests", 0) > 0 and c.get("outcome") == "success" for c in calls
        ):
            errors.append({"case_key": case["case_key"], "reason": "no successful cloud generation request"})
    return errors


def render_report(results, output):
    for language in ["zh", "en"]:
        selected = [r for r in results if r["language"] == language]
        lines = [f"# EvalOps {language} report", "", "Adapted end-to-end protocols; no official leaderboard claim.", "",
                 "| Dataset | Protocol | Run | Execution | Gate |", "|---|---|---|---|---|"]
        for r in selected:
            lines.append(f"| {r['dataset']} | {r['protocol']} | {r['run_id']} | {r['status']} | {r['gate'].get('status', 'unavailable')} |")
        for r in selected:
            lines += ["", f"## {r['dataset']}", "", "```json", json.dumps({"metrics": r["metrics"], "gate": r["gate"]}, ensure_ascii=False, indent=2), "```", ""]
        (output / f"report-{language}.md").write_text("\n".join(lines), encoding="utf-8")


def test_suite(args):
    out = args.output
    out.mkdir(parents=True, exist_ok=True)
    checks = [([sys.executable, "-m", "unittest", "discover", "-s", "scripts/evalops", "-p", "test_*.py"], ROOT, "adapters"),
              (["go", "test", "-json", "./internal/evalops/...", "./evaldata/wiki-prompt-cache", "./internal/types/...", "./internal/models/modelcall/...", "./internal/models/embedding/...", "./internal/models/chat/...", "./internal/models/rerank/...", "./internal/application/repository/...", "./internal/application/service/...", "./internal/database/...", "./internal/handler/...", "./internal/router/...", "./internal/container/..."], ROOT, "backend"),
              (["go", "test", "-json", "./..."], ROOT / "client", "client"),
              (["go", "test", "-json", "./cmd/eval/..."], ROOT / "cli", "cli"),
              (["npm.cmd" if os.name == "nt" else "npm", "run", "test:evalops"], ROOT / "frontend", "frontend"),
              (["go", "test", "-count=1", "-json", "./..."], ROOT / "cli", "cli-all"),
              (["go", "vet", "./..."], ROOT / "cli", "cli-vet"),
              (["npm.cmd" if os.name == "nt" else "npm", "run", "type-check"], ROOT / "frontend", "frontend-types"),
              (["npm.cmd" if os.name == "nt" else "npm", "run", "build"], ROOT / "frontend", "frontend-build")]
    # Never inherit opt-ins for upstream live model tests into this offline job.
    offline_env = {**os.environ, "WEKNORA_MEMORY_EVAL_MODEL": "",
                   "DEEPSEEK_API_KEY": "", "SILICONFLOW_API_KEY": "", "ALIYUN_API_KEY": ""}
    selected = getattr(args, "check", None)
    pattern = getattr(args, "go_test_pattern", None)
    if pattern:
        checks = [(argv + ["-run", pattern] if argv[:2] == ["go", "test"] else argv, cwd, name)
                  for argv, cwd, name in checks]
    enabled = set(selected or ["adapters", "backend", "client", "cli", "frontend"])
    results = {name: command(argv, cwd, out / f"{name}.log", env=offline_env) for argv, cwd, name in checks if name in enabled}
    (out / "checks.json").write_bytes(canonical(results))
    return int(any(results.values()))


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    sub = parser.add_subparsers(dest="action", required=True)
    p = sub.add_parser("prepare")
    p.add_argument("--profile", choices=["pilot", "stage2", "quick", "full"], default="quick")
    p.add_argument("--dataset", action="append")
    p.add_argument("--cache", type=Path, default=ROOT / "artifacts/datasets/cache")
    p.add_argument("--output", type=Path, default=ROOT / "artifacts/datasets/quick")
    p.add_argument("--download", action="store_true")
    p.add_argument("--accept-unverified-license", action="store_true")
    p.add_argument("--quality-protocol", choices=["public-quality-v2"])
    p.add_argument("--source-issue-policy", choices=["reject", "retain-e2e-v2"], default="reject",
                   help="Explicit reviewed E2E adaptation retaining original erroneous span/sentence annotations")
    p.add_argument("--embedding", default="REPLACE_WITH_EMBEDDING_MODEL_ID")
    p.add_argument("--generation", default="REPLACE_WITH_CHAT_MODEL_ID")
    p = sub.add_parser("run")
    p.add_argument("--input", type=Path, required=True)
    p.add_argument("--output", type=Path, required=True)
    p.add_argument("--baselines", type=Path)
    p.add_argument("--establish-baseline", action="store_true")
    p.add_argument("--smoke-only", action="store_true", help="Chain validation only; no baseline candidate, retain gate inconclusive, stop after failure")
    p.add_argument("--campaign", type=Path, help="Explicit authorization and cumulative stage ceilings")
    p.add_argument("--stage", choices=["pilot", "stage2", "quick", "paired", "degradation", "recovery", "rerank", "full", "embedding-cache", "wiki-cache"])
    p.add_argument("--allow-paid", action="store_true")
    p.add_argument("--budget", type=Path)
    p.add_argument("--timeout", default="12h")
    p = sub.add_parser("test")
    p.add_argument("--check", action="append", choices=["adapters", "backend", "client", "cli", "frontend", "cli-all", "cli-vet", "frontend-types", "frontend-build"], help="Run only relevant checks, retaining offline environment isolation")
    p.add_argument("--go-test-pattern", help="Target necessary Go checks while retaining offline isolation")
    p.add_argument("--output", type=Path, default=ROOT / "artifacts/evalops-tests")
    args = parser.parse_args()
    try:
        return {"prepare": prepare_suite, "run": run_suite, "test": test_suite}[args.action](args) or 0
    except Exception as error:
        print(f"evalops: {error}", file=sys.stderr)
        return 2


if __name__ == "__main__":
    raise SystemExit(main())
