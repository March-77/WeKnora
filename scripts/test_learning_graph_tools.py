import importlib.util
from pathlib import Path
import unittest

ROOT = Path(__file__).resolve().parents[1]
def load(name):
    spec = importlib.util.spec_from_file_location(name.replace('-', '_'), ROOT / 'scripts' / (name + '.py'))
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module

class LearningGraphToolTests(unittest.TestCase):
    def test_lifecycle_never_uses_shared_compose(self):
        lifecycle = load('learning-graph')
        command = [str(arg) for arg in lifecycle.compose('down')]
        self.assertIn('weknora-learning-graph', command)
        self.assertIn(str(ROOT / 'docker/compose.learning-graph.yaml'), command)
        self.assertNotIn('-v', command)
        self.assertNotIn(str(ROOT / 'docker-compose.yml'), command)
        self.assertEqual(command[command.index('--project-directory') + 1], str(ROOT))

    def test_build_contexts_and_private_artifacts_stay_isolated(self):
        composition = (ROOT / 'docker/compose.learning-graph.yaml').read_text(encoding='utf-8')
        contexts = [line.split(':', 1)[1].strip() for line in composition.splitlines()
                    if line.strip().startswith('context:')]
        self.assertEqual(contexts, ['.', './frontend', '.'])
        self.assertIn('image: paradedb/paradedb:v0.22.2-pg17', composition)
        self.assertIn('learning-postgres17:/var/lib/postgresql/data', composition)
        for context in contexts:
            self.assertTrue((ROOT / context).resolve().is_relative_to(ROOT))
        ignored = (ROOT / '.dockerignore').read_text(encoding='utf-8').splitlines()
        self.assertIn('.local/learning-graph/', ignored)
        self.assertIn('.git', ignored)

    def test_seed_quotes_sql_literals(self):
        seed = load('learning-graph-seed')
        self.assertEqual(seed.literal("student's; content"), "'student''s; content'")

    def test_intervals_require_multiple_independent_clusters(self):
        tool = load('learning-graph-intervals')
        report = {'evidence_class': 'synthetic_regression', 'dataset_sha256': 'fixture', 'cases': [
            {'kind': 'mastery', 'group': 'one-person', 'method': method, 'metrics': {'brier': .2}}
            for method in ('production', 'read_count')]}
        result = tool.intervals(report, draws=20)
        self.assertTrue(all(item['ci95'] is None for item in result['intervals']))

    def test_undefined_precision_stays_missing(self):
        tool = load('learning-graph-intervals')
        self.assertIsNone(tool.estimate([{'metrics': {'accepted': 0, 'correct_accepted': 0}}], 'precision'))

if __name__ == '__main__':
    unittest.main()
