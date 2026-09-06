#!/usr/bin/env python3
"""Validate Learning Graph documentation fixtures without network access.

This checker intentionally uses only the Python standard library. JSON Schema
files are parsed here; full draft-2020-12 validation is performed by the Go
evaluator invoked by `make learning-graph-eval`.
"""

from __future__ import annotations

import json
import math
import re
import sys
from collections import Counter
from datetime import datetime
from pathlib import Path
from typing import Any

ROOT = Path(__file__).resolve().parents[1]
BENCHMARK = ROOT / "benchmarks" / "learning-graph"
FIXTURES = BENCHMARK / "fixtures"
SCHEMAS = BENCHMARK / "schemas"

REQUIRED_DOCS = (
    ROOT / "docs" / "learning-graph.md",
    ROOT / "docs" / "api" / "learning-graph.md",
    ROOT / "docs" / "acceptance-matrix.md",
    ROOT / "demo" / "runbook.md",
    ROOT / "demo" / "env.example",
    ROOT / "submission.example.yaml",
    BENCHMARK / "README.md",
    BENCHMARK / "DATA_CARD.md",
)

EXPECTED_STRATA = {
    "source_ref_exact",
    "title_alias_exact",
    "lexical",
    "ambiguous_reject",
    "unrelated_reject",
}


def fail(message: str) -> None:
    raise AssertionError(message)


def load_json(path: Path) -> Any:
    try:
        with path.open(encoding="utf-8") as handle:
            return json.load(handle)
    except (OSError, json.JSONDecodeError) as exc:
        fail(f"{path.relative_to(ROOT)}: {exc}")


def load_jsonl(path: Path) -> list[dict[str, Any]]:
    rows: list[dict[str, Any]] = []
    try:
        with path.open(encoding="utf-8") as handle:
            for line_number, raw in enumerate(handle, 1):
                if not raw.strip():
                    fail(f"{path.relative_to(ROOT)}:{line_number}: blank JSONL line")
                try:
                    value = json.loads(raw)
                except json.JSONDecodeError as exc:
                    fail(f"{path.relative_to(ROOT)}:{line_number}: {exc}")
                if not isinstance(value, dict):
                    fail(f"{path.relative_to(ROOT)}:{line_number}: row must be an object")
                rows.append(value)
    except OSError as exc:
        fail(f"{path.relative_to(ROOT)}: {exc}")
    return rows


def unique_ids(rows: list[dict[str, Any]], label: str) -> None:
    ids = [row.get("id") for row in rows]
    if any(not isinstance(item, str) or not item for item in ids):
        fail(f"{label}: every row needs a non-empty string id")
    duplicates = [item for item, count in Counter(ids).items() if count > 1]
    if duplicates:
        fail(f"{label}: duplicate ids: {duplicates}")


def normalize_title(value: str) -> str:
    return " ".join(value.casefold().strip().split())


def target_candidate(row: dict[str, Any]) -> dict[str, Any]:
    target = row["expected"]["slug"]
    matches = [candidate for candidate in row["candidates"] if candidate["slug"] == target]
    if len(matches) != 1:
        fail(f"{row['id']}: expected slug must identify exactly one candidate")
    return matches[0]


def check_mapping() -> None:
    rows = load_jsonl(FIXTURES / "mapping-cases.jsonl")
    unique_ids(rows, "mapping-cases")
    if len(rows) < 100:
        fail(f"mapping-cases: expected at least 100 rows, found {len(rows)}")

    counts = Counter(row.get("stratum") for row in rows)
    if set(counts) != EXPECTED_STRATA:
        fail(f"mapping-cases: strata mismatch: {dict(counts)}")
    too_small = {name: counts[name] for name in EXPECTED_STRATA if counts[name] < 20}
    if too_small:
        fail(f"mapping-cases: each stratum needs at least 20 rows: {too_small}")

    for row in rows:
        row_id = row["id"]
        if row.get("schema_version") != 1 or row.get("synthetic") is not True:
            fail(f"{row_id}: fixture must be schema v1 and explicitly synthetic")
        candidates = row.get("candidates")
        if not isinstance(candidates, list) or len(candidates) < 2:
            fail(f"{row_id}: at least two candidates are required")
        slugs = [candidate.get("slug") for candidate in candidates]
        if len(slugs) != len(set(slugs)):
            fail(f"{row_id}: duplicate candidate slug")
        scores = [candidate.get("lexical_score") for candidate in candidates]
        if any(not isinstance(score, (int, float)) or not 0 <= score <= 1 for score in scores):
            fail(f"{row_id}: candidate score outside [0,1]")

        expected = row.get("expected", {})
        stratum = row["stratum"]
        if stratum in {"source_ref_exact", "title_alias_exact", "lexical"}:
            if expected.get("decision") != "map" or expected.get("method") != stratum:
                fail(f"{row_id}: accepted stratum has inconsistent expectation")
            target = target_candidate(row)
            if stratum == "source_ref_exact":
                source_ref = row["input"].get("source_ref")
                if not source_ref or source_ref not in target.get("source_refs", []):
                    fail(f"{row_id}: target does not contain exact source_ref")
            elif stratum == "title_alias_exact":
                given = normalize_title(row["input"].get("title", ""))
                names = [target.get("title", ""), *target.get("aliases", [])]
                if given not in {normalize_title(name) for name in names}:
                    fail(f"{row_id}: target title/alias is not an exact normalized match")
            else:
                target_score = target["lexical_score"]
                runner_up = max(
                    candidate["lexical_score"]
                    for candidate in candidates
                    if candidate["slug"] != target["slug"]
                )
                if target_score < 0.7 or target_score - runner_up < 0.2:
                    fail(f"{row_id}: lexical case lacks a safe threshold/margin")
        elif stratum == "ambiguous_reject":
            if expected != {
                "decision": "reject",
                "slug": None,
                "method": None,
                "reason": "ambiguous",
            }:
                fail(f"{row_id}: ambiguous case has inconsistent expectation")
            ordered = sorted(scores, reverse=True)
            if ordered[0] - ordered[1] > 0.05:
                fail(f"{row_id}: ambiguous scores are not close enough")
        elif stratum == "unrelated_reject":
            if expected != {
                "decision": "reject",
                "slug": None,
                "method": None,
                "reason": "no_relevant_candidate",
            }:
                fail(f"{row_id}: unrelated case has inconsistent expectation")
            if max(scores) > 0.1:
                fail(f"{row_id}: unrelated candidate is above fixture rejection ceiling")


def metric(rows: list[dict[str, Any]], field: str) -> dict[str, Any]:
    brier = sum((row[field] - row["outcome"]) ** 2 for row in rows) / len(rows)
    bins: list[dict[str, Any]] = []
    ece = 0.0
    for index in range(10):
        lower, upper = index / 10, (index + 1) / 10
        selected = [
            row
            for row in rows
            if row[field] >= lower
            and (row[field] <= upper if index == 9 else row[field] < upper)
        ]
        mean = sum(row[field] for row in selected) / len(selected) if selected else 0.0
        accuracy = sum(row["outcome"] for row in selected) / len(selected) if selected else 0.0
        ece += len(selected) / len(rows) * abs(mean - accuracy)
        bins.append(
            {
                "lower": lower,
                "upper": upper,
                "upper_inclusive": index == 9,
                "count": len(selected),
                "mean_confidence": mean,
                "empirical_accuracy": accuracy,
            }
        )
    return {"brier_score": brier, "ece": ece, "bins": bins}


def close(actual: float, expected: float, tolerance: float, label: str) -> None:
    if not math.isfinite(actual) or abs(actual - expected) > tolerance:
        fail(f"{label}: expected {expected}, got {actual}")


def check_metric(actual: dict[str, Any], expected: dict[str, Any], tolerance: float, label: str) -> None:
    close(actual["brier_score"], expected["brier_score"], tolerance, f"{label}.brier")
    close(actual["ece"], expected["ece"], tolerance, f"{label}.ece")
    if len(actual["bins"]) != len(expected["bins"]):
        fail(f"{label}: bin count mismatch")
    for index, (got, want) in enumerate(zip(actual["bins"], expected["bins"])):
        if got["count"] != want["count"]:
            fail(f"{label}.bins[{index}]: count mismatch")
        close(got["mean_confidence"], want["mean_confidence"], tolerance, f"{label}.bins[{index}].confidence")
        close(got["empirical_accuracy"], want["empirical_accuracy"], tolerance, f"{label}.bins[{index}].accuracy")


def check_calibration() -> None:
    rows = load_jsonl(FIXTURES / "calibration-cases.jsonl")
    unique_ids(rows, "calibration-cases")
    if len(rows) < 20:
        fail(f"calibration-cases: expected at least 20 rows, found {len(rows)}")
    for row in rows:
        if row.get("schema_version") != 1 or row.get("synthetic") is not True:
            fail(f"{row.get('id')}: calibration row must be schema v1 and synthetic")
        for field in ("prediction", "baseline_prediction"):
            value = row.get(field)
            if not isinstance(value, (int, float)) or not 0 <= value <= 1:
                fail(f"{row['id']}: {field} outside [0,1]")
        if row.get("outcome") not in (0, 1):
            fail(f"{row['id']}: outcome must be 0 or 1")
        count = row.get("baseline_read_count")
        if not isinstance(count, int) or count < 0:
            fail(f"{row['id']}: invalid baseline_read_count")

    golden = load_json(FIXTURES / "calibration-expected.json")
    if golden["sample_count"] != len(rows):
        fail("calibration-expected: sample_count mismatch")
    tolerance = golden["float_tolerance"]
    check_metric(metric(rows, "prediction"), golden["learning_model"], tolerance, "learning_model")
    check_metric(metric(rows, "baseline_prediction"), golden["read_count_baseline"], tolerance, "read_count_baseline")


def parse_datetime(value: str, label: str) -> None:
    try:
        datetime.fromisoformat(value.replace("Z", "+00:00"))
    except (TypeError, ValueError) as exc:
        fail(f"{label}: invalid RFC3339 timestamp: {exc}")


def check_evidence() -> None:
    fixture = load_json(FIXTURES / "evidence-sequences.json")
    cases = fixture.get("cases", [])
    unique_ids(cases, "evidence-sequences")
    if len(cases) < 10:
        fail("evidence-sequences: expected at least 10 cases")
    required = {
        "ev-empty-prior",
        "ev-half-life",
        "ev-revoked-ignored",
        "ev-browse-cap",
        "ev-future-clamped",
        "ev-order-a",
        "ev-order-b",
        "ev-generation-reject",
    }
    missing = required - {case["id"] for case in cases}
    if missing:
        fail(f"evidence-sequences: missing boundary cases: {sorted(missing)}")
    for case in cases:
        parse_datetime(case["as_of"], case["id"] + ".as_of")
        evidence_ids = [item["id"] for item in case["evidence"]]
        if len(evidence_ids) != len(set(evidence_ids)):
            fail(f"{case['id']}: duplicate evidence id")
        for item in case["evidence"]:
            parse_datetime(item["occurred_at"], case["id"] + "." + item["id"])


def check_prerequisites() -> None:
    fixture = load_json(FIXTURES / "prerequisite-graph.json")
    nodes = fixture.get("nodes", [])
    slugs = [node.get("slug") for node in nodes]
    if len(slugs) != len(set(slugs)):
        fail("prerequisite-graph: duplicate node slug")
    expectations = fixture["expectations"]
    covered = set(expectations["eligible"]) | set(expectations["ineligible"])
    if covered != set(slugs):
        fail("prerequisite-graph: expectations must cover every node exactly")
    if set(expectations["eligible"]) & set(expectations["ineligible"]):
        fail("prerequisite-graph: node cannot be both eligible and ineligible")
    if any(expectations["hard_violation_counts"].values()):
        fail("prerequisite-graph: golden hard-violation counts must be zero")


def check_docs_and_templates() -> None:
    missing = [str(path.relative_to(ROOT)) for path in REQUIRED_DOCS if not path.is_file()]
    if missing:
        fail(f"missing documentation artifacts: {missing}")

    for path in (ROOT / "docs" / "learning-graph.md", ROOT / "demo" / "runbook.md"):
        text = path.read_text(encoding="utf-8")
        if text.count("```") % 2:
            fail(f"{path.relative_to(ROOT)}: unbalanced fenced code block")

    env_path = ROOT / "demo" / "env.example"
    variables: dict[str, str] = {}
    for raw in env_path.read_text(encoding="utf-8").splitlines():
        line = raw.strip()
        if not line or line.startswith("#"):
            continue
        if "=" not in line:
            fail(f"demo/env.example: invalid line: {raw}")
        key, value = line.split("=", 1)
        variables[key] = value
    required = {
        "LG_BASE_URL",
        "LG_KB_ID",
        "LG_TOKEN_A",
        "LG_TOKEN_B",
        "LG_EXPECTED_POSTGRES_VERSION",
        "LG_EXPECTED_SQLITE_VERSION",
    }
    if not required <= variables.keys():
        fail(f"demo/env.example: missing variables: {sorted(required - variables.keys())}")
    for key in ("LG_KB_ID", "LG_TOKEN_A", "LG_TOKEN_B"):
        if not variables[key].startswith("replace-with-"):
            fail(f"demo/env.example: {key} must remain an explicit placeholder")
    if re.search(r"(?i)(sk-[a-z0-9]{16,}|bearer\s+[a-z0-9._-]{16,})", env_path.read_text(encoding="utf-8")):
        fail("demo/env.example: possible committed secret")

    submission = (ROOT / "submission.example.yaml").read_text(encoding="utf-8")
    for marker in ("TEMPLATE ONLY", "version: 1", "student:", "topic:", "result:", "repository:", "REPLACE_AFTER_FINAL_FREEZE"):
        if marker not in submission:
            fail(f"submission.example.yaml: missing safety marker {marker!r}")


def check_schema_files() -> None:
    expected = {
        "mapping-case.schema.json",
        "calibration-case.schema.json",
        "calibration-expected.schema.json",
        "prerequisite-graph.schema.json",
        "evidence-sequences.schema.json",
        "evaluation-result.schema.json",
    }
    found = {path.name for path in SCHEMAS.glob("*.json")}
    if found != expected:
        fail(f"schema file set mismatch: found {sorted(found)}")
    for path in sorted(SCHEMAS.glob("*.json")):
        schema = load_json(path)
        if schema.get("$schema") != "https://json-schema.org/draft/2020-12/schema":
            fail(f"{path.relative_to(ROOT)}: must declare JSON Schema draft 2020-12")


def main() -> int:
    checks = (
        ("schemas", check_schema_files),
        ("mapping", check_mapping),
        ("calibration", check_calibration),
        ("evidence", check_evidence),
        ("prerequisites", check_prerequisites),
        ("docs/templates", check_docs_and_templates),
    )
    for label, check in checks:
        check()
        print(f"ok: {label}")
    print("Learning Graph assets: all offline checks passed")
    return 0


if __name__ == "__main__":
    try:
        raise SystemExit(main())
    except AssertionError as exc:
        print(f"ERROR: {exc}", file=sys.stderr)
        raise SystemExit(1)
