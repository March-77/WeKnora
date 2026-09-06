"""Read-only diagnostics for exported answer metrics; never replaces scores.

The locked metric protocol is preserved. These warnings identify evidence that
needs review before accepting a baseline, rather than defining a new scorer.
"""
import argparse
import json
from pathlib import Path
import re

from datasets import canonical


def visible_answer(answer):
    # Used solely for diagnostic comparisons, never as evaluator input.
    return re.sub(r"<kb\b[^>]*?/?>", "", answer, flags=re.IGNORECASE)


def diagnose(detail):
    case = detail["case"]
    metadata = case.get("input_snapshot", {})
    answer = case.get("generated_answer") or ""
    visible = visible_answer(answer)
    metrics = {m["metric_name"]: m.get("value") for m in detail.get("metrics", [])}
    issues = []
    if answer != visible and metrics.get("answer_em") == 0:
        issues.append({"code": "ANSWER_METRIC_INCLUDES_CITATIONS", "severity": "interpretation_limit"})
    groups = metadata.get("answer_groups", [])
    aliases = [str(a) for g in groups for a in (g if isinstance(g, list) else [g]) if a]
    fake = metadata.get("fake_answer")
    if fake and any(str(fake).casefold() == a.casefold() for a in aliases):
        issues.append({"code": "COUNTERFACTUAL_LABEL_EQUALS_GOLD", "severity": "source_limit"})
    if metrics.get("rgb_answer_accuracy") == 1 and not metadata.get("expected_refusal"):
        for group in groups:
            choices = [str(a) for a in (group if isinstance(group, list) else [group]) if a]
            raw_hits = [a for a in choices if a.casefold() in answer.casefold()]
            visible_hits = [a for a in choices if a.casefold() in visible.casefold()]
            if raw_hits and not visible_hits:
                issues.append({"code": "RGB_MATCH_IN_CITATION_ONLY", "severity": "score_review_required", "aliases": raw_hits})
            elif visible_hits and all(re.fullmatch(r"[+-]?\d+(?:\.\d+)?%?", a) for a in visible_hits):
                if not any(re.search(r"(?<![\d.])" + re.escape(a) + r"(?![\d.])", visible) for a in visible_hits):
                    issues.append({"code": "RGB_NUMERIC_SUBSTRING_MATCH", "severity": "score_review_required", "aliases": visible_hits})
    return issues


def review(input_dir, output):
    if output.exists():
        raise ValueError("preserve existing review; use a new output path")
    rows = []
    checked = 0
    for path in sorted(input_dir.glob("*/evidence/case-details.jsonl")):
        for line in path.read_text(encoding="utf-8").splitlines():
            detail = json.loads(line)
            checked += 1
            issues = diagnose(detail)
            if issues:
                case = detail["case"]
                rows.append({"dataset": path.parent.parent.name, "run_id": case["run_id"], "case_key": case["case_key"], "issues": issues})
    output.parent.mkdir(parents=True, exist_ok=True)
    output.write_bytes(canonical({"checked_cases": checked, "warnings": rows, "original_scores_modified": False,
                                  "replacement_quality_scores": None, "formal_baseline_approved": False}))
    return rows


if __name__ == "__main__":
    p = argparse.ArgumentParser(description=__doc__)
    p.add_argument("--input", type=Path, required=True)
    p.add_argument("--output", type=Path, required=True)
    args = p.parse_args()
    result = review(args.input, args.output)
    print(json.dumps({"cases_with_warnings": len(result), "original_scores_modified": False}))
