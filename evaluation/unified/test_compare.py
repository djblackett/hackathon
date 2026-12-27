"""Synthetic observations only. Never opens the private workspace."""

import unittest

from compare import corpus, names, pilot


def seen(m1="", m2=(), new=(), action="review", text="Readable evidence for naming"):
    pool = [dict(Base=b, Class="informative") for b in new]
    result = dict(Pool=pool, Action=action, Name="medium", Identity="informative" if new else "unidentified")
    return dict(
        recovery=(m1 or "recovered-file") + ".txt",
        nativeCandidates=[m1] if m1 else None,
        ranked=[dict(Base=b) for b in m2] or None,
        policy=dict(Action=action, Name="medium"),
        unified=result,
        unifiedRecovery=result,
        text=text,
        preview="",
    )


class Compare(unittest.TestCase):
    def test_fallback_only_fills_empty_pools(self):
        self.assertEqual(names(seen("old", ["ranked"]))["fallback"], "ranked")
        self.assertEqual(names(seen("old"))["fallback"], "old")

    def test_technical_fallback_is_silence(self):
        self.assertEqual(names(seen())["m1_recovery"], "")

    def test_ratings_need_the_exact_name(self):
        rows = [("a", seen("old", ["tide-tables"], ["harbour-tide-tables"])), ("b", seen("tide", (), ["tide"]))]
        key = [dict(id=i, format="text", names=dict(rules=r)) for i, r in (("a", "tide-tables"), ("b", ""))]
        got = pilot(rows, key, [{"tide-tables": 4}, {"tide": 3}])
        new = got["methods"]["unified"]
        self.assertEqual((new["unverified"], new["generic"], new["verified_useful"]), (1, 1, 1))
        self.assertEqual(new["rated_files"], 2)
        self.assertEqual(new["unverified_but_resembles_a_name_rated_informative"], 1)
        self.assertEqual(got["methods"]["m2_rules"]["informative"], 1)
        self.assertEqual(got["five_missing_pools"]["text"]["unified"], {"generic": 1})

    def test_unrated_files_are_excluded(self):
        key = [dict(id="a", format="text", names=dict(rules="x"))]
        got = pilot([("a", seen("x", ["x"], ["x"]))], key, [None])
        self.assertEqual(got["methods"]["unified"]["rated_files"], 0)
        self.assertIsNone(got["methods"]["unified"]["verified_useful_coverage"])

    def test_new_acceptance_is_reported(self):
        got = corpus([("a", seen("", ["one"], ["two"], "accept"))], [set()])
        self.assertFalse(got["accept_only_where_m2_accepts_the_same_name"])

    def test_lost_and_technical_names(self):
        got = corpus([("a", seen("microsoft-office-word"))], [set()])
        self.assertEqual(got["unified_against_fallback"], {"lost": 1, "lost_only_technical_text": 1})
        self.assertEqual(got["fallback"]["screened_coverage"], 0)


if __name__ == "__main__":
    unittest.main()
