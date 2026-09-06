import importlib.util
from pathlib import Path
from collections import Counter
import unittest

spec=importlib.util.spec_from_file_location('ednet',Path(__file__).with_name('learning-graph-ednet.py'))
ednet=importlib.util.module_from_spec(spec);spec.loader.exec_module(ednet)

class EdNetAdapterTests(unittest.TestCase):
    def test_first_response_and_actual_completion_time(self):
        q={'q1':dict(tags='7',bundle_id='b1',correct_answer='a',part='5')}
        rows=[dict(question_id='q1',user_answer='b',timestamp='1000',elapsed_time='300',solving_id='1'),
              dict(question_id='q1',user_answer='a',timestamp='2000',elapsed_time='100',solving_id='2')]
        counts=Counter();got=ednet.select_records(rows,q,counts)
        self.assertEqual(len(got),1);self.assertEqual(got[0]['correct'],0)
        self.assertEqual(got[0]['end'],1300);self.assertEqual(counts['repeated_item'],1)

    def test_no_fabricated_single_skill_for_multitag_item(self):
        q={'q1':dict(tags='7;8',bundle_id='b1',correct_answer='a',part='5')}
        r=dict(question_id='q1',user_answer='a',timestamp='1000',elapsed_time='1',solving_id='1')
        counts=Counter();self.assertEqual(ednet.select_records([r],q,counts),[])
        self.assertEqual(counts['excluded_non_single_skill'],1)

    def test_common_bundle_always_has_same_split(self):
        self.assertTrue(any(ednet.heldout('b'+str(i)) for i in range(100)))

    def test_baselines_exclude_future_boundary_and_same_development_learner(self):
        training=[('other',dict(skill='skill/1',correct=1,end=9)),
                  ('other',dict(skill='skill/1',correct=0,end=10)),
                  ('other',dict(skill='skill/2',correct=0,end=11)),
                  ('self',dict(skill='skill/1',correct=0,end=1))]
        rates,popularity,prior=ednet.baseline_statistics(training,10,'self')
        self.assertEqual(dict(rates),{'skill/1':[1,1]})
        self.assertEqual(dict(popularity),{'skill/1':1})
        self.assertAlmostEqual(prior,2/3)
