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
