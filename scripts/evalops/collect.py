#!/usr/bin/env python3
"""Read-only export/recovery of complete case and stage evidence from a run."""
import argparse
import json
from pathlib import Path
import urllib.parse

from cache_experiment import api
from datasets import canonical, digest


def collect_ledger(run_id, output):
    rows, offset, seen, expected = [], 0, set(), None
    while True:
        query = urllib.parse.urlencode({"run_id": run_id, "limit": 200, "offset": offset})
        page = api("model-calls?" + query)
        if expected is None:
            expected = page["total"]
        if expected != page["total"]:
            raise ValueError("terminal run ledger changed during export")
        for row in page["items"]:
            if row["id"] in seen or row.get("run_id") != run_id:
                raise ValueError("duplicate or unrelated ledger evidence")
            seen.add(row["id"])
            rows.append(row)
        (output / f"ledger-page-{offset:06d}.json").write_bytes(canonical(page))
        offset += len(page["items"])
        if offset == expected:
            break
        if not page["items"] or offset > expected:
            raise ValueError("incomplete ledger pagination")
    (output / "model-call-ledger.jsonl").write_bytes(b"".join(canonical(row) for row in rows))
    return rows


def collect(run_id, output):
    run = api("runs/" + urllib.parse.quote(run_id, safe=""))
    if run["run"]["status"] not in ["succeeded", "failed", "cancelled"]:
        raise ValueError("run is not terminal; recovery workers may still be processing it")
    output.mkdir(parents=True, exist_ok=False)
    (output / "run.json").write_bytes(canonical(run))
    offset, details, seen, expected = 0, [], set(), None
    while True:
        page = api(f"runs/{urllib.parse.quote(run_id, safe='')}/cases?limit=200&offset={offset}")
        if expected is None:
            expected = page["total"]
        if expected != page["total"]:
            raise ValueError("terminal run cases changed during export")
        (output / f"cases-page-{offset:06d}.json").write_bytes(canonical(page))
        for item in page["items"]:
            if item['id'] in seen:
                raise ValueError('duplicate case evidence across pages')
            seen.add(item['id'])
            detail = api(f"runs/{urllib.parse.quote(run_id, safe='')}/cases/{urllib.parse.quote(item['id'], safe='')}")
            details.append(detail)
        offset += len(page["items"])
        if offset == page["total"]:
            break
        if not page["items"] or offset > page["total"]:
            raise ValueError("incomplete case pagination")
    if len(details) != run["run"]["total_cases"]:
        raise ValueError("case evidence count mismatch")
    (output / "case-details.jsonl").write_bytes(b"".join(canonical(r) for r in details))
    predictions = []
    for detail in details:
        c = detail["case"]
        checkpoints = [s for s in detail["stages"] if s["stage_name"] == "generation" and s["status"] == "succeeded"]
        latest = max(checkpoints, key=lambda s: s["attempt"]) if checkpoints else None
        output_snapshot = latest.get("output_snapshot", {}) if latest else {}
        if isinstance(output_snapshot, str):
            output_snapshot = json.loads(output_snapshot)
        predictions.append({"case_key": c["case_key"], "answer": c.get("generated_answer", ""),
                            "retrieved_passage_ids": output_snapshot.get("retrieved_passage_ids"),
                            "status": c["status"], "metrics": detail["metrics"]})
    (output / "predictions.jsonl").write_bytes(b"".join(canonical(r) for r in predictions))
    collect_ledger(run_id, output)
    files = sorted(p.name for p in output.iterdir() if p.is_file())
    (output / "evidence.manifest.json").write_bytes(canonical({"run_id": run_id, "sha256": {p: digest((output/p).read_bytes()) for p in files}}))
    return details


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--run", required=True)
    p.add_argument("--output", type=Path, required=True)
    a = p.parse_args()
    collect(a.run, a.output)
