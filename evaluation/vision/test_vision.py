"""python3 -B -m unittest discover -s evaluation/vision (no corpus or model needed)"""

import importlib.util
import json
import sys
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import truth
from truth import CONCEPTS, VOCABULARY, above, below


class Vocabulary(unittest.TestCase):
    def test_every_concept_has_a_parent_in_its_own_facet(self):
        self.assertEqual(len(CONCEPTS), len(VOCABULARY["concepts"]))
        for i, c in CONCEPTS.items():
            self.assertTrue(c["say"], i)
            for a in above(i):
                self.assertEqual(CONCEPTS[a]["facet"], c["facet"])
            self.assertIn(i, below(i))

    def test_names_make_no_claim_about_a_person(self):
        words = {w for c in CONCEPTS.values() for w in (c["name"] + " " + " ".join(c["say"])).lower().split()}
        self.assertFalse(words & {"man", "woman", "boy", "girl", "elderly", "asian", "african", "christian", "muslim", "jewish", "gay", "disabled", "pregnant", "nurse", "wife", "husband"})

    def test_dataset_labels_point_to_real_concepts(self):
        for table in (truth.COCO, truth.OPEN, truth.PLACES):
            for label, ids in table.items():
                self.assertFalse(set(ids) - set(CONCEPTS), label)


class Truth(unittest.TestCase):
    def test_a_label_confirms_everything_broader(self):
        yes, no = truth.truth(dict(group="places", scene="beach"))
        self.assertLessEqual({"beach", "coast", "nature"}, yes)
        self.assertFalse(yes & no)

    def test_presumed_labels_never_contradict_the_main_one(self):
        r = dict(group="places", scene="beach")
        yes, _ = truth.truth(r)
        self.assertFalse(truth.presumed(r) & yes)
        self.assertIn("kitchen", truth.presumed(r))


class Lock(unittest.TestCase):
    def test_public_files_are_pinned(self):
        lock = json.loads((HERE / "public.json").read_text())
        text = json.dumps(lock)
        self.assertNotIn("http://localhost", text)
        self.assertGreaterEqual(text.count("sha256"), 10)


@unittest.skipUnless(importlib.util.find_spec("numpy"), "needs numpy")
class Decisions(unittest.TestCase):
    def setUp(self):
        import numpy as np
        import decide

        self.np, self.d = np, decide

    def scores(self, **s):
        p = self.np.zeros(len(self.d.IDS))
        for i, v in s.items():
            p[self.d.AT[i.replace("_", "-")]] = v
        return p

    def test_names(self):
        for want, s in (("cat library", dict(photo=0.9, cat=0.9, library=0.9)), ("chart", dict(chart=0.95, skyline=0.9)), ("", dict(photo=0.9, cat=0.7)), ("swimming pool", dict(photo=0.9, swimming=0.9, swimming_pool=0.9))):
            said, _ = self.d.name(self.scores(**s))
            self.assertEqual(" ".join(CONCEPTS[c]["name"] for c, _ in said), want)

    def test_fit_recovers_a_known_rule(self):
        rng = self.np.random.default_rng(1)
        x = rng.normal(size=(20000, 2))
        y = rng.random(20000) < 1 / (1 + self.np.exp(-(x @ [2, -1] - 0.5)))
        self.assertLess(abs(self.d.fit(x, y.astype(float), 0) - [-0.5, 2, -1]).max(), 0.1)


if __name__ == "__main__":
    unittest.main()
