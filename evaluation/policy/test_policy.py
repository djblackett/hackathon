"""python -m unittest discover -s evaluation/policy (needs no files and no model)."""

import sys
import unittest
from collections import Counter
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import measure
import verdicts


def picture(**c):
    return dict(dict(captions=[], objects=[], word="", scene="", labels=[], yes=[], no=[], ruled_out=[], group="coco"), **c)


class Policy(unittest.TestCase):
    def answers(self):
        a = verdicts.Answers.__new__(verdicts.Answers)
        dog = picture(captions=["a dog runs on a beach"] * 5, no=["cat"], yes=["dog"])
        a.pictures = {"p/dog": ("category", verdicts.look.Truth(dog))}
        a.pages = {"p/form": ("page", dict(headings=["Harbour dredging survey"]), "Harbour dredging survey 2019 depth of the channel")}
        return a

    def test_verdicts(self):
        a = self.answers()
        for path, name, want in (("p/dog", "dog-on-beach", "right"), ("p/dog", "", "none"), ("p/form", "harbour-dredging-survey", "right"), ("p/form", "depth-channel", "unknown"), ("p/form", "invoice-from-mars-rover", "wrong"), ("p/else", "anything", "unknown")):
            self.assertEqual(a.judge(path, name), want, (path, name))
        self.assertEqual(a.more("p/dog", "dog-on-beach", "dog"), 1)
        self.assertEqual(a.more("p/form", "x", ""), 0)

    def test_table_compares_with_the_baseline(self):
        a = self.answers()
        name = lambda n, level="descriptive": dict(name=n, level=level, basis="model")
        base = {"p/dog": name("dog", "category"), "p/form": name("harbour-dredging-survey")}
        same = verdicts.table(a, base, base)
        self.assertEqual((same["improved"], same["harmed"], same["newly_wrong"], same["named"]), (0, 0, 0, 2))
        t = verdicts.table(a, {"p/dog": name("dog-on-beach"), "p/form": name("invoice-from-mars-rover")}, base)
        self.assertEqual((t["improved"], t["harmed"], t["newly_wrong"]), (1, 1, 1))
        self.assertEqual(sum(t["pictures"].values()) + sum(t["pages"].values()), 2)

    def test_an_answer_replaces_a_name_only_when_there_is_one(self):
        before = {"a": dict(name="dog", level="category", basis=""), "b": dict(name="cat", level="category", basis="")}
        got = verdicts.from_escalate({"files": [{"path": "a", "answer": {"name": "dog on beach"}}, {"path": "b", "problem": "not asked"}]}, before)
        self.assertEqual([got["a"]["name"], got["b"]["name"]], ["dog on beach", "cat"])

    def test_repetition_ignores_times_only(self):
        f = lambda name, ms: {"files": [{"path": "a", "finding": "generic", "millis": ms, "proposal": {"name": name, "level": "category", "review": "check"}}]}
        self.assertEqual(measure.names(f("dog", 1)), measure.names(f("dog", 9)))
        self.assertNotEqual(measure.names(f("dog", 1)), measure.names(f("cat", 1)))

    def test_memory_covers_children(self):
        import os

        self.assertGreater(measure.tree(os.getpid()), 5)
        self.assertEqual(measure.tree(2**22 + 1), 0)


if __name__ == "__main__":
    unittest.main()
