import copy
import unittest

from review_quality import diagnose


class QualityReviewTests(unittest.TestCase):
    def example(self, answer, gold, fake=None):
        return {"case": {"generated_answer": answer, "input_snapshot": {"answer_groups": [gold], "fake_answer": fake}},
                "metrics": [{"metric_name": "rgb_answer_accuracy", "value": 1}]}

    def test_numeric_substring_is_flagged_without_mutation(self):
        row = self.example("增长12.3%。", "2.3%", "12.3%")
        original = copy.deepcopy(row)
        self.assertEqual(diagnose(row)[0]["code"], "RGB_NUMERIC_SUBSTRING_MATCH")
        self.assertEqual(row, original)
        self.assertEqual(diagnose(self.example("增长2.3%。", "2.3%")), [])

    def test_uuid_match_does_not_count_as_visible_answer(self):
        row = self.example('有64个成员国。<kb chunk_id="ab10cd" />', "10", "64")
        self.assertEqual(diagnose(row)[0]["code"], "RGB_MATCH_IN_CITATION_ONLY")

    def test_unchanged_counterfactual_is_a_source_warning(self):
        row = self.example("James Cameron", "James Cameron", "James Cameron")
        self.assertEqual(diagnose(row)[0]["code"], "COUNTERFACTUAL_LABEL_EQUALS_GOLD")

    def test_retrieval_and_valid_aliases_are_not_flagged(self):
        self.assertEqual(diagnose({"case": {"input_snapshot": {"task": "retrieval"}}, "metrics": []}), [])
        row = self.example("April 28", ["28 April", "April 28"])
        self.assertEqual(diagnose(row), [])
