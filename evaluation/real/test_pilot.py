"""Entirely synthetic answers. Do not open or update any user session."""

import json
import tempfile
import unittest
from pathlib import Path

from analyse import judgement
from pilot import METHODS, outcome, pairs, records, risks
from serve import unfinished, validate
from test_real import fixture, completed


class Pilot(unittest.TestCase):
    def setUp(self):
        self.queue, self.key = fixture()
        self.review = completed("anon", self.queue)
        self.item = self.queue["items"][0]
        self.vote = self.review["answers"][self.item["token"]]

    def test_unidentifiable_candidate(self):
        self.vote["grades"][0] = 5
        self.vote["best"] = None
        validate(self.review, self.queue, True)
        self.assertIsNone(judgement(self.key["rows"][0], self.item, self.vote))
        self.assertEqual(outcome([5, 1, 4])["acceptance"], 0.5)
        self.vote["best"] = 0
        with self.assertRaises(ValueError):
            validate(self.review, self.queue, True)

    def test_resume_only_one_unlocked_file(self):
        self.review.pop("final")
        self.vote["done"] = False
        with tempfile.TemporaryDirectory() as tmp:
            directory = Path(tmp)
            path = directory / "anon.json"
            path.write_text(json.dumps(self.review))
            self.assertEqual(unfinished(directory, self.queue), ("anon", 30))
            (directory / "anon.export.json").write_text("{}")
            with self.assertRaises(ValueError):
                unfinished(directory, self.queue)

    def test_pilot_rejects_short_or_superseded_bindings(self):
        with self.assertRaises(ValueError):
            records(self.review, self.queue, self.key)
        self.queue["items"] *= 10
        self.key["rows"] *= 10
        self.review.pop("final")
        with self.assertRaises(ValueError):
            records(self.review, self.queue, self.key)
        self.vote["hashes"] = []
        with self.assertRaises(ValueError):
            records(self.review, self.queue, self.key, draft=True)

    def test_draft_uses_only_completed_answers_and_is_never_final(self):
        from copy import deepcopy

        for i in range(3, 30):
            item = dict(self.item, token="synthetic-" + str(i))
            self.queue["items"].append(item)
            self.key["rows"].append(self.key["rows"][0])
            self.review["answers"][item["token"]] = deepcopy(self.vote)
        for a in self.review["answers"].values():
            a["revealed"] = True
        export = deepcopy(self.review)
        draft = self.review
        draft.pop("final")
        self.vote.update(done=False, grades=[4, 5, None], best=None)
        draft["answers"].pop(self.queue["items"][1]["token"])
        before = json.dumps(draft)
        rows, status = records(draft, self.queue, self.key, draft=True)
        self.assertEqual((len(rows), status["partial"], status["absent"]), (28, 1, 1))
        self.assertEqual(before, json.dumps(draft))
        with self.assertRaises(ValueError):
            records(draft, self.queue, self.key)
        self.assertEqual(len(records(export, self.queue, self.key)[0]), 30)
        with self.assertRaises(ValueError):
            records(export, self.queue, self.key, draft=True)

    def test_thresholds_respect_ties_and_unresolved(self):
        def case(g):
            return dict(grade={"rules": g}, names={"rules": "same"}, scores={"rules": 0.5})

        (point,) = risks([case(3), case(1), case(5)], "rules")
        self.assertEqual(point["n"], 2)
        self.assertEqual(point["risk"], 0.5)
        self.assertEqual(point["below_informative"], 2)
        self.assertEqual(risks([], "rules"), [])

    def test_shared_credit_one_vote(self):
        row = self.key["rows"][0]
        result = judgement(row, self.item, self.vote)
        self.assertTrue(result["useful"]["client"])
        self.assertTrue(result["useful"]["rules"])
        both = pairs([dict(row, grade=dict.fromkeys(METHODS, 4))])["client-rules"]
        self.assertEqual(both["same_proposal"], 1)
        self.assertEqual(both["both"], 1)


if __name__ == "__main__":
    unittest.main()
