import json
from contextlib import closing
from pathlib import Path
import sqlite3
import tempfile
import unittest
from unittest.mock import patch

from campaign import allocate, reserve
import acceptance
import cache_experiment


class EntryBudgetTests(unittest.TestCase):
    def test_existing_history_required_and_all_arms_share_ceiling(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            auth = dict(authorized=True, authorization_reference="offline test", currency="CNY",
                        max_cost_nanos=50, stages={"probe": 10, "embedding-cache": 30, "wiki-cache": 20},
                        state_file="state.sqlite")
            path = root / "campaign.json"
            path.write_text(json.dumps(auth))
            budget = dict(maxCostNanos=10, currency="CNY")
            with self.assertRaisesRegex(ValueError, "existing adjacent"):
                reserve(path, "embedding-cache", "disabled", budget)
            allocate(root / "state.sqlite", auth, "probe", "previous", 10, "CNY")
            for arm in ["disabled", "cold", "warm"]:
                reserve(path, "embedding-cache", arm, budget)
            reserve(path, "wiki-cache", "wiki", budget)
            with self.assertRaisesRegex(ValueError, "exhausted"):
                reserve(path, "wiki-cache", "retry", budget)
            with closing(sqlite3.connect(root / "state.sqlite")) as db:
                self.assertEqual(db.execute("SELECT SUM(ceiling), COUNT(*) FROM allocations").fetchone(), (50, 5))

    def test_cache_rejects_missing_campaign_before_any_execution(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            config = root / "benchmark.json"
            config.write_text(json.dumps({"budget": {"maxCostNanos": 10, "currency": "CNY"}}))
            with patch("sys.argv", ["cache", "--config", str(config), "--output", str(root / "out"),
                                    "--execute", "--allow-paid", "--budget", str(config)]), patch.object(cache_experiment, "binary") as binary:
                with self.assertRaises(SystemExit): cache_experiment.main()
                binary.assert_not_called()

    def test_acceptance_forwards_campaign_and_stage(self):
        with tempfile.TemporaryDirectory() as tmp:
            args = ["acceptance", "--output", str(Path(tmp) / "out"), "--baselines", "baseline.json", "--cache", "cache",
                    "--allow-paid", "--budget", "budget.json", "--campaign", "campaign.json", "--stage", "paired"]
            env = {key: "offline-test" for key in ["WEKNORA_HOST", "WEKNORA_API_KEY", "EVALOPS_EMBEDDING_MODEL_ID", "EVALOPS_CHAT_MODEL_ID"]}
            with patch("sys.argv", args), patch.dict("os.environ", env), patch.object(acceptance.subprocess, "run") as run:
                run.return_value.returncode = 0
                self.assertEqual(acceptance.main(), 0)
                command = run.call_args_list[-1].args[0]
                self.assertEqual(command[command.index("--campaign")+1], "campaign.json")
                self.assertEqual(command[command.index("--stage")+1], "paired")
