"""Offline, read-only evidence and readiness inventory. Never calls a provider."""
import argparse
from contextlib import closing
import json
from pathlib import Path
import sqlite3
import subprocess

from datasets import canonical, digest
from suite import ROOT, read


def audit(output):
    output.mkdir(parents=True, exist_ok=False)
    cloud = ROOT / "artifacts/cloud"
    manifest_path = cloud / "stage2-001/review/evidence-files.sha256.json"
    manifest = read(manifest_path)
    failures = [name for name, expected in manifest["sha256"].items()
                if not (cloud / name).is_file() or digest((cloud / name).read_bytes()) != expected]
    rescored = [json.loads(line) for line in (cloud / "scoring-v2-validation/stage2-rescore-v2.jsonl").read_text(encoding="utf-8").splitlines()]
    datasets, changes = [], []
    for dataset in sorted({r["dataset"] for r in rescored}):
        rows = [r for r in rescored if r["dataset"] == dataset]
        old = [{m["metric_name"]: m.get("value") for m in r["original_metrics"]} for r in rows]
        names = rows[0]["v2_scores"]
        datasets.append({"dataset": dataset, "language": rows[0]["language"], "cases": len(rows),
                         "v1": {name: sum(r[name] for r in old)/len(rows) for name in names},
                         "v2": {name: sum(r["v2_scores"][name] for r in rows)/len(rows) for name in names}})
        for row, original in zip(rows, old):
            name = "rgb_answer_accuracy"
            if name in names and original[name] != row["v2_scores"][name]:
                changes.append({"dataset": dataset, "case_key": row["case_key"], "run_id": row["run_id"],
                                "v1": original[name], "v2": row["v2_scores"][name]})
    campaign = read(cloud / "authorization/campaign.json")
    uri = (cloud / "authorization/campaign-state.sqlite").resolve().as_uri()+"?mode=ro"
    with closing(sqlite3.connect(uri, uri=True)) as db:
        allocations = dict(db.execute("SELECT stage,SUM(ceiling) FROM allocations GROUP BY stage"))
        allocation_count = db.execute("SELECT count(*) FROM allocations").fetchone()[0]
    sources = read(ROOT / "benchmarks/public/sources.lock.json")
    source_ids = [d["id"] for d in sources["datasets"]]
    raw = {}
    from datasets import verify
    for entry in sources["datasets"]:
        for spec in entry["files"]:
            path = cloud / "source-cache" / spec["local"]
            verify(path, spec)
            raw[spec["local"]] = {"bytes": path.stat().st_size, "sha256": digest(path.read_bytes())}
    baseline_path = ROOT / "docs/evalops/baselines/public-quality-v2-quick-20260910.json"
    baseline = read(baseline_path) if baseline_path.exists() else None
    baseline_registry = ({"path": baseline_path.relative_to(ROOT).as_posix(),
                          "sha256": digest(baseline_path.read_bytes()), "status": baseline.get("status"),
                          "quality_acceptance_pass": baseline.get("quality_acceptance_pass")}
                         if baseline else None)
    summary = {"operation": "offline_audit", "provider_requests": 0,
               "code_commit": subprocess.check_output(["git", "rev-parse", "HEAD"], cwd=ROOT, text=True).strip(),
               "working_tree_dirty": bool(subprocess.check_output(["git", "status", "--porcelain"], cwd=ROOT)),
               "historical_manifest_sha256": digest(manifest_path.read_bytes()),
               "historical_files_checked": len(manifest["sha256"]), "historical_hash_failures": failures,
               "locked_source_ids": source_ids, "locked_files": raw, "locked_bytes": sum(r["bytes"] for r in raw.values()),
               "scoring_version": "v2", "rescored_cases": len(rescored), "dataset_results": datasets,
               "rgb_score_changes": changes, "original_scores_modified": False,
               "historical_stage2_has_paired_baseline": False,
               "controlled_baseline_registry": baseline_registry,
               "campaign": {"allocations": allocations, "allocation_count": allocation_count,
                            "limit_nanos": campaign["max_cost_nanos"],
                            "remaining_nanos": campaign["max_cost_nanos"]-sum(allocations.values())}}
    (output / "summary.json").write_bytes(canonical(summary))
    if failures: raise ValueError("historical evidence hash mismatch")
    return summary


if __name__ == "__main__":
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument("--output", type=Path, required=True)
    result = audit(parser.parse_args().output)
    print(json.dumps({k: result[k] for k in ["historical_files_checked", "historical_hash_failures", "locked_bytes", "rescored_cases", "rgb_score_changes", "campaign"]}))
