import argparse
import json
import os
from pathlib import Path
import sys
import tempfile
import unittest
from unittest.mock import patch

import suite


class OfflineSuiteTests(unittest.TestCase):
    def test_clears_live_model_opt_ins_and_runs_client_in_its_module(self):
        calls = []

        def command(argv, cwd, log, env):
            calls.append((argv, cwd, env))
            return 1 if log.stem == "backend" else 0

        with tempfile.TemporaryDirectory() as directory, patch.dict(os.environ, {
            "WEKNORA_MEMORY_EVAL_MODEL": "do-not-call",
            "DEEPSEEK_API_KEY": "do-not-call", "SILICONFLOW_API_KEY": "do-not-call", "ALIYUN_API_KEY": "do-not-call",
        }), patch.object(suite, "command", side_effect=command):
            out = Path(directory)
            self.assertEqual(suite.test_suite(argparse.Namespace(output=out)), 1)
            checks = json.loads((out / "checks.json").read_text())
            self.assertEqual(checks, dict(adapters=0, backend=1, client=0, cli=0, frontend=0))
        for _, _, env in calls:
            for key in ("WEKNORA_MEMORY_EVAL_MODEL", "DEEPSEEK_API_KEY", "SILICONFLOW_API_KEY", "ALIYUN_API_KEY"):
                self.assertEqual(env[key], "")
        self.assertTrue(any(cwd == suite.ROOT / "client" for _, cwd, _ in calls))
        self.assertFalse(any("./client/..." in argv for argv, _, _ in calls))

    def test_logs_unicode_and_preserves_exit_code(self):
        with tempfile.TemporaryDirectory() as directory:
            log = Path(directory) / "output.log"
            code = suite.command([sys.executable, "-c", "import sys; sys.stdout.buffer.write('中文日志'.encode('utf-8')); sys.exit(3)"], log=log)
            self.assertEqual(code, 3)
            self.assertEqual(log.read_text(encoding="utf-8"), "中文日志")

    def test_missing_executable_is_recorded_as_failure(self):
        with tempfile.TemporaryDirectory() as directory:
            log = Path(directory) / "output.log"
            self.assertEqual(suite.command([Path(directory) / "missing"], log=log), 127)
            self.assertIn("could not start command", log.read_text(encoding="utf-8"))
