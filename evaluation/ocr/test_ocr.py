"""python3 -B -m unittest discover -s evaluation/ocr (no corpus or engine needed)"""

import json
import re
import sys
import unittest
from collections import Counter
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from evaluate import judge, near, supported
from score import compare, covered, rows, summary, tokens

box = lambda text, x, y, w=50, h=10: dict(text=text, box=[x, y, x + w, y + h])


class Scores(unittest.TestCase):
    def test_words_ignore_order_case_and_outer_punctuation(self):
        c = compare([box("Harbour", 0, 0), box("Été", 60, 0)], [box("été,", 60, 50), box("(HARBOUR)", 0, 50)], distance=False)
        self.assertEqual((c["hit"], c["truth"], c["found"]), (2, 2, 2))
        self.assertEqual(tokens("Ete") == tokens("Été"), False)

    def test_repeated_words_need_repeated_hits(self):
        c = compare([box("a", 0, 0), box("a", 60, 0)], [box("a", 0, 0)], distance=False)
        self.assertEqual(summary(c)["word_recall"], 0.5)

    def test_rows_read_left_to_right(self):
        self.assertEqual(rows([box("c", 0, 30), box("b", 60, 1), box("a", 0, 0)]), "a b c")

    def test_detection_uses_area(self):
        self.assertEqual(covered([0, 0, 10, 10], [[0, 0, 5, 10]]), 0.5)
        self.assertEqual(covered([0, 0, 10, 10], [[20, 0, 30, 10]]), 0)

    def test_text_on_a_picture_without_any_counts_against_precision(self):
        s = summary(compare([], [box("ghost", 0, 0)]))
        self.assertEqual((s["word_precision"], s["word_recall"]), (0, None))


class Names(unittest.TestCase):
    def fact(self, role, text):
        return dict(role=role, text=text, producer="ocr:fake", origin="inferred")

    def test_title_needs_most_words_and_little_else(self):
        self.assertEqual(near("harbour-safety-review", "Harbour Safety Review"), (1, 1))
        self.assertLess(near("harbour", "Harbour Safety Review")[0], 0.6)
        self.assertEqual(supported("xq-zz", "Harbour Safety"), 0)

    def test_judgement(self):
        name = dict(base="harbour-safety-review", **{"class": "informative"}, facts=[self.fact("title", "Harbour Safety Review")])
        f = dict(reading=dict(outcome="read", steps=[dict(action="read"), dict(action="retry")]), names=[name], action="review", facts=[self.fact("date", "2020-02-01")])
        c = judge(dict(group="x", words=[box("Harbour Safety Review", 0, 0)], headings=["Harbour Safety Review"], date="01/02/2020"), f)
        self.assertEqual((c["calls"], c["retries"], c["title_top"], c["date_right"], c["date_wrong"], c["misleading"]), (2, 1, 1, 1, 0, 0))
        name["base"] = "qzx-vvw"
        self.assertEqual(judge(dict(group="x", words=[]), f)["misleading"], 1)


class Published(unittest.TestCase):
    def test_the_lock_names_sources_but_holds_no_content(self):
        lock = (HERE / "public.json").read_text()
        self.assertGreater(len(re.findall(r"[0-9a-f]{64}", lock)), 100)
        self.assertNotIn('"words"', lock)

    def test_results_hold_only_aggregates(self):
        path = HERE.parent / "results/m4b-1.json"
        if not path.exists():
            self.skipTest("not written yet")
        data = json.loads(path.read_text())
        self.assertNotIn("/home/", json.dumps(data))
        del data["environment"], data["version"]

        def check(x):  # recognised text could only appear as a string value
            for v in x.values():
                check(v) if isinstance(v, dict) else self.assertIsInstance(v, (int, float, type(None)))
                for k in x:
                    self.assertRegex(k, r"^[\w:+ -]{1,40}$")

        check(data)


if __name__ == "__main__":
    unittest.main()
