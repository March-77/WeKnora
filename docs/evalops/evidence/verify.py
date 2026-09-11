"""Verify the published report/evidence bundle offline with Python's standard library."""
import hashlib
import json
from pathlib import Path


def main():
    root = Path(__file__).resolve().parents[1]
    manifest = json.loads((root / "MANIFEST.json").read_text(encoding="utf-8"))
    for name, expected in manifest["sha256"].items():
        path = (root / name).resolve()
        if not path.is_relative_to(root) or not path.is_file():
            raise ValueError(f"missing or unsafe member: {name}")
        if hashlib.sha256(path.read_bytes()).hexdigest() != expected:
            raise ValueError(f"hash mismatch: {name}")
    def read(name):
        return json.loads((root / name).read_text(encoding="utf-8-sig"))
    base = read("baselines/public-quality-v2-quick-20260910.json")
    pair = read("evidence/paired-audit.json")
    drop = read("evidence/degradation-audit.json")
    cache = read("evidence/cache-report-data.json")
    totals = read("evidence/cumulative-audit.json")["totals"]
    assert len(base["baselines"]) == 10
    assert sum(x["cases"] for x in base["datasets"]) == 640
    assert sum(x["originals"] for x in base["datasets"]) == 320
    assert pair["cases"] == drop["cases"] == 640
    assert pair["gate_counts"] == {"pass": 5, "inconclusive": 5}
    assert drop["gate_counts"] == {"fail": 8, "inconclusive": 2}
    assert [x["provider_requests"] for x in cache["embedding"][:3]] == [140, 140, 0]
    assert totals["provider_requests_including_probe"] == 21754
    assert totals["estimated_cost_nanos_including_probe"] == 45860930400
    screenshots = read("evidence/screenshots-original-manifest.json")["screenshots"]
    assert len(screenshots) == 19
    for item in screenshots:
        path = root / "evidence/screenshots" / Path(item["file"]).name
        assert hashlib.sha256(path.read_bytes()).hexdigest() == item["sha256"]
    print(json.dumps({"files_verified": len(manifest["sha256"]), "screenshots_verified": 19,
                      "baseline_original_questions": 320, "expanded_cases": 640,
                      "historical_provider_requests": 21754, "new_provider_requests": 0,
                      "validation": "offline bundle integrity and recorded counts; not a new model evaluation"}))


if __name__ == "__main__":
    main()
