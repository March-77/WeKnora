import json
from pathlib import Path
import tempfile
import unittest

from campaign import allocate
from datasets import sample, rgb_scenarios
from suite import ROOT, smoke_chain_errors
from unittest.mock import patch
from datasets import canonical, digest, prepare, cmrc
from collect import collect_ledger


class CloudPreparationTests(unittest.TestCase):
    def test_smoke_rejects_empty_search_even_when_run_and_generation_succeed(self):
        detail = {"case": {"case_key": "q", "input_snapshot": {"task": "qa"}}, "calls": [
            {"call_type": "embedding", "input_bytes": 0},
            {"call_type": "chat", "provider_requests": 1, "outcome": "success"}]}
        self.assertEqual(len(smoke_chain_errors([detail])), 1)
        detail["calls"][0]["input_bytes"] = 42
        self.assertEqual(smoke_chain_errors([detail]), [])
        detail["calls"].pop()
        self.assertEqual(len(smoke_chain_errors([detail])), 1)
        detail["case"]["input_snapshot"]["task"] = "retrieval"
        self.assertEqual(smoke_chain_errors([detail]), [])

    def test_unselected_source_error_is_recorded_but_never_replaces_a_selected_case(self):
        ids = sample([{"case_key": "q1"}, {"case_key": "q2"}], 2, 2026)
        data = {"data": [{"paragraphs": [{"context": "answer", "qas": [
            {"id": ids[0]["case_key"], "question": "q", "answers": [{"text": "answer", "answer_start": 0}]},
            {"id": ids[1]["case_key"], "question": "q", "answers": [{"text": "answer", "answer_start": 99}]}]}]}]}
        with self.assertRaises(ValueError):
            cmrc(data)
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            source = canonical(data)
            (root / "data.json").write_bytes(source)
            entry = {"id": "cmrc2018-zh", "adapter": "cmrc", "language": "zh", "official_protocol": "test", "license": {"status": "declared"},
                     "files": [{"role": "data", "local": "data.json", "size": len(source), "sha256": digest(source)}]}
            result = prepare(entry, root, root / "one", 1, 2026, 1)
            self.assertEqual(result["sampling"]["selected_ids"], [ids[0]["case_key"]])
            self.assertEqual(len(result["source_annotation_issues"]), 1)
            with self.assertRaisesRegex(ValueError, "no replacement or label repair"):
                prepare(entry, root, root / "two", 2, 2026, 1)
            self.assertEqual((root / "data.json").read_bytes(), source)

    def test_ledger_exports_all_pages_and_rejects_duplicates(self):
        pages = [{"items": [{"id": "1", "run_id": "r"}], "total": 2}, {"items": [{"id": "2", "run_id": "r"}], "total": 2}]
        with tempfile.TemporaryDirectory() as tmp, patch("collect.api", side_effect=pages):
            rows = collect_ledger("r", Path(tmp))
            self.assertEqual(len(rows), 2)
        with tempfile.TemporaryDirectory() as tmp, patch("collect.api", side_effect=[pages[0], pages[0]]):
            with self.assertRaises(ValueError):
                collect_ledger("r", Path(tmp))

    def test_stages_are_nested_and_preserve_formal_gate(self):
        profiles = [json.loads((ROOT / f"benchmarks/public/{p}.json").read_text()) for p in ["pilot", "stage2", "quick"]]
        self.assertEqual([p["case_limit"] for p in profiles], [2, 8, 32])
        self.assertEqual(profiles[0]["distractors"], 16)
        records = [{"case_key": str(i)} for i in range(100)]
        selections = [sample(records, p["case_limit"], p["seed"]) for p in profiles]
        self.assertEqual(selections[0], selections[1][:2])
        self.assertEqual(selections[1], selections[2][:8])
        for p in profiles:
            self.assertEqual(p["minimum_pairs"], 24)
            self.assertFalse(p["retrieval"]["rerank"])
            self.assertFalse(p["budget"]["allowPaid"])

    def test_campaign_persists_across_runs_and_rejects_replay(self):
        auth = {"authorized": True, "authorization_reference": "synthetic offline test only", "currency": "CNY", "max_cost_nanos": 100, "stages": {"pilot": 60, "stage2": 60}}
        with tempfile.TemporaryDirectory() as tmp:
            db = Path(tmp) / "campaign.db"
            allocate(db, auth, "pilot", "first", 60, "CNY")
            for stage, name, ceiling, currency in [("pilot", "second", 1, "CNY"), ("stage2", "second", 41, "CNY"), ("full", "third", 1, "CNY"), ("stage2", "second", 1, "USD"), ("pilot", "first", 60, "CNY")]:
                with self.assertRaises(ValueError):
                    allocate(db, auth, stage, name, ceiling, currency)
            row = allocate(db, auth, "stage2", "last", 40, "CNY")
            self.assertEqual(row["campaign_remaining_nanos"], 0)

    def test_unauthorized_template_never_allocates(self):
        with tempfile.TemporaryDirectory() as tmp:
            db = Path(tmp) / "campaign.db"
            with self.assertRaises(ValueError):
                allocate(db, {"authorized": False}, "pilot", "first", 1, "CNY")
            self.assertFalse(db.exists())
