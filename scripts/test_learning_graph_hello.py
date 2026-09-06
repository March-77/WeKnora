import argparse
import hashlib
import importlib.util
import json
from pathlib import Path
from types import SimpleNamespace
import unittest

from learning_graph_hello_config import ROOT, local_path


class TextbookReproductionTests(unittest.TestCase):
    def test_paths_cannot_escape_worktree(self):
        with self.assertRaises(argparse.ArgumentTypeError):
            local_path('../outside-private-auth.json')

    def test_included_publisher_files_match_original_manifest(self):
        base = ROOT / 'demo/textbook'
        manifest = json.loads((base / 'manifest.json').read_text(encoding='utf-8'))
        for entry in manifest['files'] + manifest['sections']:
            path = base / entry.get('path', entry.get('file'))
            self.assertEqual(hashlib.sha256(path.read_bytes()).hexdigest(), entry['sha256'], str(path))

    def test_formative_answers_execute_publisher_code(self):
        spec = importlib.util.spec_from_file_location('hello_practice', ROOT / 'scripts/learning-graph-hello-practice.py')
        p = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(p)
        p.CONFIG = SimpleNamespace(inputs=ROOT / 'demo/textbook')
        self.assertEqual(sum(len(q) for q in p.instruments().values()), 12)


if __name__ == '__main__':
    unittest.main()
