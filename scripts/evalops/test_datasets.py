"""Synthetic format fixtures only; never benchmark results."""
import hashlib
import json
from pathlib import Path
import tempfile
import unittest

from datasets import cmrc, hotpot, rgb, rgb_scenarios, retrieval, sample, fetch_file, verify, canonical, digest, prepare
from official_export import export
from suite import config_for


class AdapterTests(unittest.TestCase):
    def test_quality_protocol_adds_answer_gates_without_changing_legacy(self):
        root = Path(__file__).resolve().parents[2]
        profile = json.loads((root / "benchmarks/public/quick.json").read_text())
        for adapter, metric in [("cmrc", "answer_f1"), ("rgb", "rgb_answer_accuracy"), ("retrieval", None)]:
            manifest = {"source_lock": {"adapter": adapter}, "dataset": "sample", "sha256": {"dataset.jsonl": "d", "fixtures.jsonl": "f"}}
            legacy = config_for(manifest, profile, "embedding", "generation")
            config = config_for(manifest, profile, "embedding", "generation", quality_protocol="public-quality-v2")
            self.assertEqual(set(legacy["thresholds"]), {"recall", "mrr"})
            self.assertEqual(set(config["thresholds"]), {"recall", "mrr"} | ({metric} if metric else set()))
            self.assertEqual(config["retrieval"], legacy["retrieval"])
            self.assertEqual(config["generation"], legacy["generation"])
            self.assertEqual(config["compare"]["minPairedCases"], 24)

    def test_reviewed_source_issue_policy_retains_gold_and_default_rejects(self):
        from unittest.mock import patch
        source = {"data": [{"paragraphs": [{"context": "北京大学", "qas": [{"id": "q", "question": "哪里", "answers": [{"text": "北京大学", "answer_start": 1}]}]}]}]}
        entry = {"id": "cmrc-test", "adapter": "cmrc", "language": "zh", "license": {"status": "declared"}, "official_protocol": {}, "files": [{"role": "data"}]}
        with tempfile.TemporaryDirectory() as tmp:
            p = Path(tmp); src = p / "source.json"; src.write_bytes(canonical(source))
            with patch("datasets.fetch_file", return_value=src):
                with self.assertRaisesRegex(ValueError, "invalid source evidence"):
                    prepare(entry, p, p / "strict", 0, 2026, 0)
                manifest = prepare(entry, p, p / "reviewed", 0, 2026, 0, source_issue_policy="retain-e2e-v2")
            case = json.loads((p / "reviewed/dataset.jsonl").read_text(encoding="utf-8"))
            self.assertEqual(case["metadata"]["answer_spans"], source["data"][0]["paragraphs"][0]["qas"][0]["answers"])
            self.assertEqual(manifest["selected_source_issue_ids"], ["q"])
            self.assertFalse(manifest["selected_evidence_validated"])
            self.assertFalse(manifest["source_labels_modified"])

    def test_sampling_independent_of_source_order(self):
        data = [{"case_key": str(i)} for i in range(100)]
        self.assertEqual(sample(data, 10, 2026), sample(list(reversed(data)), 10, 2026))
        self.assertNotEqual(sample(data, 10, 2026), sample(data, 10, 2027))

    def test_qrels_mapping_and_missing_evidence(self):
        corpus = [{"id": "p", "text": "evidence"}]
        query = [{"id": "q", "text": "question"}]
        cases, docs = retrieval(corpus, query, [{"qid": "q", "pid": "p", "score": 2}], "zh")
        self.assertEqual(cases[0]["metadata"]["qrels"], {"p": 2})
        self.assertEqual(cases[0]["expected_answer"], "")
        with self.assertRaises(ValueError):
            retrieval(corpus, query, [{"qid": "q", "pid": "missing", "score": 1}], "zh")

    def test_cmrc_spans_and_aliases(self):
        data = {"data": [{"paragraphs": [{"context": "北京大学", "qas": [{"id": "q", "question": "哪所大学？", "answers": [{"text": "北京大学", "answer_start": 0}]}]}]}]}
        cases, docs = cmrc(data)
        self.assertEqual(cases[0]["metadata"]["answers"], ["北京大学"])
        self.assertIn(cases[0]["relevant_passage_ids"][0], docs)
        data["data"][0]["paragraphs"][0]["qas"][0]["answers"][0]["answer_start"] = 1
        with self.assertRaises(ValueError):
            cmrc(data)

    def test_hotpot_sentence_and_document_mapping(self):
        row = {"id": "q", "question": "where", "answer": "place", "type": "bridge", "level": "hard",
               "context": {"title": ["A", "B"], "sentences": [["a."], ["b."]]},
               "supporting_facts": {"title": ["A", "B"], "sent_id": [0, 0]}}
        cases, docs = hotpot([row])
        self.assertEqual(len(cases[0]["relevant_passage_ids"]), 2)
        row["supporting_facts"]["sent_id"][0] = 99
        with self.assertRaises(ValueError):
            hotpot([row])

    def test_rgb_nested_groups_and_counterfactuals(self):
        row = {"id": 1, "query": "q", "answer": [["a", "alias"], "b"],
               "positive": [["source a"], ["source b"]], "negative": ["noise"]}
        cases, docs = rgb([row], "en", "integration")
        self.assertEqual(cases[0]["metadata"]["answer_groups"], [["a", "alias"], "b"])
        self.assertEqual(len(cases[0]["metadata"]["evidence_groups"]), 2)
        row.update(positive=["truth"], positive_wrong=["false"], fakeanswer="false")
        cases, docs = rgb([row], "en", "counterfactual")
        self.assertNotIn(cases[0]["metadata"]["counterfactual_ids"][0], cases[0]["relevant_passage_ids"])

    def test_download_opt_in_and_hash_mismatch(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            spec = {"local": "data.json", "size": 3, "sha256": hashlib.sha256(b"abc").hexdigest()}
            with self.assertRaises(ValueError):
                fetch_file(spec, root)
            (root / "data.json").write_bytes(b"abc")
            self.assertEqual(fetch_file(spec, root), root / "data.json")
            (root / "data.json").write_bytes(b"bad")
            with self.assertRaises(ValueError):
                fetch_file(spec, root)
            with self.assertRaises(ValueError):
                fetch_file({**spec, "local": "../outside"}, root)

    def test_git_blob_integrity(self):
        with tempfile.TemporaryDirectory() as directory:
            path = Path(directory) / "data"
            path.write_bytes(b"abc")
            verify(path, {"size": 3, "git_blob_sha1": hashlib.sha1(b"blob 3\0abc").hexdigest()})

    def test_rgb_noise_extremes_keep_gold_separate_from_context(self):
        rows = [{"id": 1, "query": "q", "answer": ["a"],
                 "positive": [f"truth{i}" for i in range(5)], "negative": [f"noise{i}" for i in range(5)]}]
        cases, _ = rgb(rows, 'zh', 'noise')
        scenarios = rgb_scenarios(cases, 2026)
        self.assertEqual(len(scenarios), 6)
        self.assertEqual(len(scenarios[-1]['metadata']['context_ids']), 5)
        self.assertTrue(scenarios[-1]['metadata']['expected_refusal'])
        self.assertFalse(set(scenarios[-1]['metadata']['context_ids']) & set(cases[0]['relevant_passage_ids']))
        self.assertFalse(cases[0]['metadata'].get('expected_refusal', False))

    def test_export_requires_predictions_not_gold_evidence(self):
        with tempfile.TemporaryDirectory() as directory:
            root = Path(directory)
            (root/'dataset.jsonl').write_bytes(canonical({'case_key':'q','metadata':{}}))
            (root/'fixtures.jsonl').write_bytes(b'')
            lock = {'source_lock': {'adapter':'hotpot'}, 'protocol':'adapted', 'official_protocol':'distractor',
                    'sha256': {n:digest((root/n).read_bytes()) for n in ['dataset.jsonl','fixtures.jsonl']}}
            (root/'dataset.lock.json').write_bytes(canonical(lock))
            (root/'predictions.jsonl').write_bytes(canonical({'case_key':'q','answer':'a'}))
            with self.assertRaisesRegex(ValueError, 'predicted supporting_facts'):
                export(root, root/'predictions.jsonl', root/'export')


if __name__ == "__main__":
    unittest.main()
