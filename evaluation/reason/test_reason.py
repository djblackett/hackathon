import json
import sys
import unittest
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
import evaluate as E

PAGE = dict(kind="page", headings=["Harbour Dredging Survey"], reference="", truth="title", text="Harbour Dredging Survey Exact location of samples 2019")
PHOTO = dict(kind="picture", yes=["castle", "building"], no=["cat"])


def mark(suggest, asks=True):
    return dict(suggest=suggest, asks=dict.fromkeys(E.POLICIES, asks))


def reply(name="", **more):
    return dict(dict(asked=True, answer=dict(name=name), wallMs=100, **{"in": 10, "out": 2, "readMs": 5, "writeMs": 5}), **more)


class Judging(unittest.TestCase):
    def test_only_published_truth_decides(self):
        self.assertEqual(E.judge(PAGE, "harbour-dredging-survey"), "right")
        self.assertEqual(E.judge(PAGE, "exact-location-of-samples"), "wrong")
        self.assertEqual(E.judge(PHOTO, "old-castle-by-a-lake"), "right")
        self.assertEqual(E.judge(PHOTO, "castle-with-a-cat"), "wrong")
        self.assertEqual(E.judge(PHOTO, "sunny-afternoon"), "unknown")
        self.assertEqual(E.judge(PHOTO, ""), "none")

    def test_an_unrated_name_is_unknown_not_wrong(self):
        f = dict(kind="native", rated={"gzip-reader": 4, "go-authors": 3})
        self.assertEqual([E.judge(f, n) for n in ("gzip-reader", "go-authors", "gzip-files")], ["right", "weak", "unknown"])

    def test_a_stored_title_that_is_wrong_counts_as_wrong(self):
        f = dict(PHOTO, kind="dispute", group="title is wrong", title="cat")
        self.assertEqual(E.judge(f, "old-cat-castle"), "wrong")

    def test_words_not_on_the_page(self):
        self.assertEqual(E.invented(PAGE, "rotterdam-dredging-survey-of-2018"), ["rotterdam", "2018"])
        self.assertEqual(E.invented(PAGE, "harbour-dredging-survey-report"), [])


    def test_accents_do_not_matter(self):
        f = dict(PAGE, headings=["Résultats de l'étude"], text="Résultats de l'étude")
        self.assertEqual(E.judge(f, "resultats-de-l-etude"), "right")
        self.assertEqual(E.invented(f, "resultats-de-l-etude"), [])


    def test_filler_adds_nothing(self):
        self.assertEqual([E.adds("bird", n) for n in ("bird-photo", "bird-in-photo", "swallow-in-flight", "")], [False, False, True, False])

    def test_the_name_as_written(self):
        self.assertEqual(E.written(dict(raw='{"name": "Old Castle, by a lake"}')), "old-castle-by-a-lake")
        self.assertEqual([E.written(a) for a in (dict(raw="{"), dict(raw="[]"), {})], ["", "", ""])


class Outcomes(unittest.TestCase):
    def test_a_longer_name_that_keeps_the_title_is_told_apart(self):
        long = E.outcome(PAGE, mark("harbour-dredging-survey"), reply("harbour-dredging-survey-exact-location-of-samples-2019"))
        lost = E.outcome(PAGE, mark("harbour-dredging-survey"), reply("exact-location"))
        self.assertEqual((long["broken"], long["title_kept"], lost["broken"], lost["title_kept"]), (True, True, True, False))

    def test_refusal_and_abstention_keep_the_current_name(self):
        for a in (reply(), reply(problem="the answer was refused: x"), None):
            o = E.outcome(PAGE, mark("harbour-dredging-survey"), a)
            self.assertEqual((o["after"], o["fixed"], o["broken"]), ("right", False, False))
        self.assertTrue(E.outcome(PAGE, mark("x"), reply())["abstained"])
        self.assertFalse(E.outcome(PAGE, mark("x"), reply(problem="p"))["abstained"])

    def test_fixed_and_broken(self):
        self.assertTrue(E.outcome(PAGE, mark("exact-location"), reply("harbour-dredging-survey"))["fixed"])
        self.assertTrue(E.outcome(PAGE, mark("harbour-dredging-survey"), reply("exact-location"))["broken"])


    def test_copies_of_one_page_count_once(self):
        a, b, c = (dict(PAGE, page=p) for p in ("one", "one", "two"))
        right, wrong = "harbour-dredging-survey", "exact-location"
        rows = [(a, E.outcome(a, mark(wrong), reply(right))), (b, E.outcome(b, mark(wrong), reply(right))), (c, E.outcome(c, mark(right), reply(wrong)))]
        self.assertEqual(E.by_source(rows), dict(source_pages_fixed=1, source_pages_broken=1))


class Results(unittest.TestCase):
    def test_published_results_are_consistent_and_hold_no_file_text(self):
        path = HERE.parent / "results/m5a.json"
        if not path.exists():
            self.skipTest("not published yet")
        raw = path.read_text()
        for private in ("/home/", ".m3-", '"raw"', '"path"', '"headings"', '"base"'):
            self.assertNotIn(private, raw)
        r = json.loads(raw)
        for by_policy in r["policies"].values():
            self.assertEqual(by_policy["never"]["asked"], 0)
            self.assertEqual(by_policy["never"]["fixed"] + by_policy["never"]["broken"], 0)
            for p in by_policy.values():
                self.assertEqual(p["right_after"] - p["right_before"], p["fixed"] - p["broken"])
                self.assertLessEqual(p["asked"], by_policy["always"]["asked"])


if __name__ == "__main__":
    unittest.main()
