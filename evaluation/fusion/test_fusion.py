import json
import sys
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from score import matches, supported


class Scores(unittest.TestCase):
    def test_additions_that_policy_allows_do_not_count_against_a_name(self):
        self.assertTrue(matches("harbour-dredging-survey-2019-07-10", "Harbour Dredging Survey"))
        self.assertTrue(matches("seaview-hardware-receipt-2019-07-10-br-3037", "Seaview Hardware", "BR-3037"))
        self.assertTrue(matches("harbour-tonnage-chart", "Harbour tonnage"))

    def test_other_words_do(self):
        self.assertFalse(matches("chart", "Harbour tonnage"))
        self.assertFalse(matches("", "Harbour tonnage"))
        self.assertFalse(matches("annual-meeting-of-the-harbour-board-in-spring", "Harbour tonnage"))

    def test_support(self):
        self.assertEqual(supported("harbour-tonnage-chart", "Harbour tonnage by year"), 1)
        self.assertEqual(supported("castle-tonnage", "Harbour tonnage by year"), 0.5)


class Results(unittest.TestCase):
    def test_published_results_are_consistent(self):
        raw = (HERE.parent / "results/m4c.json").read_text()
        for private in ("/home/", ".m3-", '"base"', '"path"'):
            self.assertNotIn(private, raw)
        r = json.loads(raw)
        for split in r["titles"].values():
            for c in split["methods"].values():
                self.assertLessEqual(c["first_right"], c["right_in_three"])
                self.assertLessEqual(c["right_in_three"], c["right_in_pool"])
                self.assertLessEqual(c["right_in_pool"], c["files"])
            self.assertEqual(sum(split["fusion_against_m4b1"].values()), split["methods"]["fusion"]["files"])
        self.assertEqual(r["native_names"]["first_name_changed"], 0)


if __name__ == "__main__":
    unittest.main()
