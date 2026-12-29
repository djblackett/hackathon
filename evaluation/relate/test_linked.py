"""Tests how linked.py counts. The files and the program aren't needed."""

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import linked  # noqa: E402


def report(steps, files="abcd", **more):
    return dict(path={f: f for f in files}, copies=[], families=[dict(files=list(files), steps=[dict(earlier=a, later=b) for a, b in steps])]) | more


class Counting(unittest.TestCase):
    place = staticmethod(lambda f: ("one" if f != "d" else "two", "abcd".index(f)))

    def test_order_follows_listed_steps(self):
        self.assertEqual(linked.orders(report(["ab", "bc"]), self.place), {"right": 3})

    def test_reversed_order_is_wrong(self):
        self.assertEqual(linked.orders(report(["ba", "bc"]), self.place), {"wrong": 1, "right": 1})

    def test_order_across_documents_is_not_right(self):
        self.assertEqual(linked.orders(report(["ad"]), self.place), {"other family": 1})

    def test_equal_files_stand_for_each_other(self):
        same = linked.groups_of(report([], texts=[dict(files=["a", "b"])]))
        self.assertEqual((same("a"), same("c")), ({"a", "b"}, {"c"}))

    def test_truth(self):
        f = lambda group, version, case="numbered": dict(group=group, version=version, case=case)
        self.assertEqual(linked.truth_of(f(1, 0), f(1, 1)), "version")
        self.assertEqual(linked.truth_of(f(1, 0), f(1, 0)), "same")
        self.assertEqual(linked.truth_of(f(1, 0), f(2, 0)), "different")
        self.assertEqual(linked.truth_of(f(1, 0, "page"), f(1, 1, "page")), "part")

    def test_no_mistake_is_no_proof(self):
        self.assertGreater(linked.rate(100, 100)["wrong_upper_95"], .02)
        self.assertLess(linked.rate(400, 400)["wrong_upper_95"], .01)
        self.assertIsNone(linked.rate(0, 0)["share"])


if __name__ == "__main__":
    unittest.main()
