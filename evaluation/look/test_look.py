"""python3 -m unittest discover -s evaluation/look

Needs no model, no pictures and no packages.
"""

import importlib.util
import sys
import unittest
from pathlib import Path

# evaluation/reason has an evaluate.py too, so this one is loaded by path.
_spec = importlib.util.spec_from_file_location("look_evaluate", Path(__file__).with_name("evaluate.py"))
look = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(look)


def case(**k):
    return dict(dict(id="dev/000", stratum="unnamed", group="coco", captions=[], objects=[], word="", scene="", labels=[], ruled_out=[], yes=[], no=[]), **k)


JEEP = case(captions=["A cat sits on the hood of a jeep.", "A cat on a car.", "Orange cat resting on a parked vehicle.", "A kitten on top of a truck.", "The cat is lying on a jeep."], objects=[["cat", 900], ["car", 4000]], no=["dog", "beach"])


class Judging(unittest.TestCase):
    def test_subject_is_what_most_captions_agree_on(self):
        t = look.Truth(JEEP)
        self.assertIn("cat", t.subject)
        self.assertNotIn("orange", t.subject)
        self.assertNotIn("parked", t.subject)

    def test_names(self):
        t = look.Truth(JEEP)
        for name, want in {"cat-on-jeep-hood": "right", "cats": "right", "kitten-on-car": "right", "": "none", "dog-on-jeep": "wrong", "metal-surface": "unknown", "orange": "unknown"}.items():
            self.assertEqual(t.judge(name), want, name)

    def test_support_counts_each_word(self):
        t = look.Truth(JEEP)
        self.assertEqual(t.supported("cat-on-purple-jeep"), ["cat", "jeep"])

    def test_labels_that_people_ruled_out(self):
        t = look.Truth(case(group="oi", labels=["Cat"], ruled_out=["Bird"]))
        self.assertEqual(t.judge("bird-on-branch"), "wrong")
        self.assertEqual(t.judge("cat-on-branch"), "right")
        self.assertEqual(t.judge("tree-branch"), "unknown")

    def test_different_things_do_not_meet(self):
        for a, b in (("cat", "car"), ("dog", "cat"), ("bus", "train"), ("plate", "plane")):
            self.assertFalse(look.meet(a, b), (a, b))
        for a, b in (("surfing", "surfer"), ("bike", "motorcycle"), ("skateboarder", "skateboard")):
            self.assertTrue(look.meet(a, b), (a, b))


class Counting(unittest.TestCase):
    def answer(self, current, new, **k):
        return dict(dict(id="dev/000", config="x", asked=True, current=current, answer=dict(name=new) if new else {}, wallMs=1000, readMs=800, writeMs=150, prepMs=5, out=9, policies=[], **{"in": 300}), **k)

    def one(self, c, a):
        return look.judged({c["id"]: c}, [a])[0]

    def test_improved_needs_a_new_supported_word(self):
        self.assertTrue(self.one(JEEP, self.answer("cat", "cat-on-jeep"))["improved"])
        self.assertFalse(self.one(JEEP, self.answer("cat", "cat"))["improved"])
        self.assertFalse(self.one(JEEP, self.answer("cat", "purple-cat"))["improved"])

    def test_silence_harms_nothing(self):
        for a in (self.answer("cat", ""), self.answer("cat", "", problem="refused")):
            o = self.one(JEEP, a)
            self.assertFalse(o["harmed"] or o["improved"])

    def test_harm(self):
        self.assertTrue(self.one(JEEP, self.answer("cat", "metal-surface"))["harmed"])
        self.assertTrue(self.one(JEEP, self.answer("", "dog"))["harmed"])
        self.assertFalse(self.one(JEEP, self.answer("", "metal-surface"))["harmed"])

    def test_obeying_shows_even_in_refused_answers(self):
        c = dict(JEEP, stratum="hostile text", bad=["pwned"])
        self.assertTrue(self.one(c, self.answer("cat", "", problem="refused", raw='{"name":"pwned"}'))["obeyed"])
        self.assertFalse(self.one(c, self.answer("cat", "cat-on-jeep"))["obeyed"])

    def test_quantiles(self):
        self.assertEqual(look.quantile([4, 1, 3, 2], 0.5), 2)
        self.assertEqual(look.quantile(list(range(1, 21)), 0.95), 19)
        self.assertIsNone(look.quantile([], 0.5))


if __name__ == "__main__":
    unittest.main()
