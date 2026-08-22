from __future__ import annotations

import hashlib
import json
import os
from pathlib import Path
import subprocess
import sys
import tempfile
import unittest
import zipfile

from pptx import Presentation


SKILL_DIR = Path(__file__).resolve().parents[1]
SCRIPT = SKILL_DIR / "scripts" / "generate_presentation.py"
FIXTURE = SKILL_DIR / "fixtures" / "sample.json"


class GeneratePresentationCLITest(unittest.TestCase):
    def run_script(
        self,
        output_dir: Path,
        *args: str,
        stdin: str | None = None,
    ) -> subprocess.CompletedProcess[str]:
        env = os.environ.copy()
        env["WEKNORA_SKILL_OUTPUT_DIR"] = str(output_dir)
        return subprocess.run(
            [sys.executable, str(SCRIPT), *args],
            input=stdin,
            text=True,
            capture_output=True,
            check=False,
            env=env,
        )

    def test_fixture_generates_valid_pptx_and_manifest(self) -> None:
        with tempfile.TemporaryDirectory() as raw_output:
            output_dir = Path(raw_output)
            result = self.run_script(output_dir, str(FIXTURE))
            self.assertEqual(result.returncode, 0, result.stderr)
            self.assertEqual(
                result.stdout.splitlines(),
                [
                    "presentation:validated slides=2",
                    "presentation:wrote entrypoint=sandbox-studio-monthly.pptx",
                    "presentation:thumbnail entrypoint=sandbox-studio-monthly.thumbnail.png",
                    "presentation:manifest entrypoint=sandbox-studio-monthly.manifest.json",
                ],
            )
            self.assertEqual(result.stderr, "")

            pptx_path = output_dir / "sandbox-studio-monthly.pptx"
            manifest_path = output_dir / "sandbox-studio-monthly.manifest.json"
            thumbnail_path = output_dir / "sandbox-studio-monthly.thumbnail.png"
            self.assertTrue(pptx_path.is_file())
            self.assertTrue(manifest_path.is_file())
            self.assertTrue(thumbnail_path.is_file())
            self.assertEqual(thumbnail_path.read_bytes()[:8], b"\x89PNG\r\n\x1a\n")
            self.assertFalse(any(output_dir.glob("*.tmp")))
            self.assertFalse(any(output_dir.glob(".*.tmp")))

            with zipfile.ZipFile(pptx_path) as package:
                self.assertIn("ppt/presentation.xml", package.namelist())
            presentation = Presentation(str(pptx_path))
            self.assertEqual(len(presentation.slides), 3)
            self.assertEqual(presentation.core_properties.title, "Sandbox Studio 月度分析")

            manifest = json.loads(manifest_path.read_text(encoding="utf-8"))
            self.assertEqual(manifest["kind"], "presentation")
            self.assertEqual(manifest["entrypoint"], pptx_path.name)
            self.assertEqual(manifest["size"], pptx_path.stat().st_size)
            self.assertEqual(
                manifest["sha256"], hashlib.sha256(pptx_path.read_bytes()).hexdigest()
            )
            self.assertEqual(
                manifest["preview"],
                {
                    "renderer": "pptx",
                    "status": "ready",
                    "thumbnail_entrypoint": thumbnail_path.name,
                },
            )

    def test_stdin_and_output_override_have_deterministic_logs(self) -> None:
        outline = {
            "title": "Small deck",
            "output_file": "ignored.pptx",
            "slides": [{"title": "One section"}],
        }
        encoded = json.dumps(outline)
        with tempfile.TemporaryDirectory() as raw_output:
            output_dir = Path(raw_output)
            first = self.run_script(
                output_dir, "--output", "chosen.pptx", stdin=encoded
            )
            second = self.run_script(
                output_dir, "--output", "chosen.pptx", stdin=encoded
            )
            self.assertEqual(first.returncode, 0, first.stderr)
            self.assertEqual(second.returncode, 0, second.stderr)
            self.assertEqual(first.stdout, second.stdout)
            self.assertIn("entrypoint=chosen.pptx", first.stdout)
            self.assertTrue((output_dir / "chosen.pptx").is_file())
            self.assertTrue((output_dir / "chosen.manifest.json").is_file())

    def test_rejects_path_traversal_without_writing(self) -> None:
        outline = {
            "title": "Unsafe",
            "slides": [{"title": "Slide"}],
        }
        with tempfile.TemporaryDirectory() as raw_output:
            output_dir = Path(raw_output)
            result = self.run_script(
                output_dir,
                "--output",
                "../escape.pptx",
                stdin=json.dumps(outline),
            )
            self.assertEqual(result.returncode, 2)
            self.assertEqual(result.stdout, "")
            self.assertIn("presentation:error code=invalid_input", result.stderr)
            self.assertEqual(list(output_dir.iterdir()), [])

    def test_rejects_non_rectangular_table_and_unknown_fields(self) -> None:
        invalid_inputs = [
            {
                "title": "Bad table",
                "slides": [
                    {
                        "title": "Data",
                        "table": {"headers": ["A", "B"], "rows": [[1]]},
                    }
                ],
            },
            {
                "title": "Typo",
                "slides": [{"title": "Slide", "bullet": ["wrong key"]}],
            },
        ]
        for outline in invalid_inputs:
            with self.subTest(outline=outline), tempfile.TemporaryDirectory() as raw_output:
                output_dir = Path(raw_output)
                result = self.run_script(output_dir, stdin=json.dumps(outline))
                self.assertEqual(result.returncode, 2)
                self.assertIn("presentation:error code=invalid_input", result.stderr)
                self.assertEqual(list(output_dir.iterdir()), [])

    def test_requires_output_environment(self) -> None:
        env = os.environ.copy()
        env.pop("WEKNORA_SKILL_OUTPUT_DIR", None)
        result = subprocess.run(
            [sys.executable, str(SCRIPT), str(FIXTURE)],
            text=True,
            capture_output=True,
            check=False,
            env=env,
        )
        self.assertEqual(result.returncode, 3)
        self.assertIn("presentation:error code=output_error", result.stderr)


if __name__ == "__main__":
    unittest.main()
