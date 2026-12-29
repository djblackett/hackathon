"""Tests how measure.py judges and counts. No corpus and no program is needed."""

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import documents as D  # noqa: E402
import measure as M  # noqa: E402

DOC = dict(title="Regional population report", words="regional population report households were counted twice in march 2024".split(), family=1)


class Judge(unittest.TestCase):
    def test_names(self):
        for name, want in [("", "none"), (None, "none"), ("regional-population-report", "right"), ("population-report", "right"), ("report", "partly"),
                           ("households-counted-march", "partly"), ("harbor-bridge-inspection", "wrong"), ("regional-population-report-of-the-harbor-bridge-in-lisbon", "wrong"), ("households-counted-2023", "wrong")]:
            self.assertEqual(M.document_judge(DOC, name), want, name)

    def test_marks_are_not_part_of_a_name(self):
        for mark in ("cut-off-copy", "fragment", "version", "copy", "crop"):
            self.assertEqual(M.MARK.sub("", f"annual-budget-possible-{mark}"), "annual-budget")
        self.assertEqual(M.MARK.sub("", "possible-outcomes"), "possible-outcomes")

    def test_own_names_stay_first(self):
        names = dict(files=[dict(id="a", path="a.pdf", proposal=dict(name="own")), dict(id="b", path="harbor-bridge.pdf", proposal={}), dict(id="c", path="1.pdf", proposal={})])
        def b(name, use, **k):
            return dict(dict(name=name, use=use, verified=use == "proposed", relation="same-text", source="b"), **k)
        combined = dict(files=[dict(id="a", borrowed=[b("other-possible-copy", "alternative")]), dict(id="c", borrowed=[b("rejected", "rejected", conflicts=["x"]), b("harbor-possible-copy", "alternative")])])
        r = M.ways(dict(names=names, combined=combined, verified=dict(files=[]), relations=dict(copies=[dict(files=["a", "b", "c"])])), lambda p: p.removesuffix(".pdf"))
        self.assertEqual(r["complete"]["a"]["name"], "own")
        self.assertEqual((r["complete"]["c"]["name"], r["complete"]["c"]["base"], r["complete"]["c"]["how"]), ("harbor-possible-copy", "harbor", "alternative"))
        self.assertEqual(r["unweighed"]["c"]["name"], "rejected")
        self.assertEqual(r["verified"]["c"]["name"], None)
        self.assertEqual(r["file names"]["a"]["name"], "harbor-bridge")

    def test_invented_names_differ(self):
        self.assertEqual(len({M.invented(i) for i in range(20000)}), 20000)


class Documents(unittest.TestCase):
    def test_title(self):
        self.assertEqual(D.title_of("x", ["ls - list directory contents", "rest"]), ("list directory contents with ls", ["rest"]))
        self.assertEqual(D.title_of("x", ["# Harbor bridge guide", "rest"]), ("Harbor bridge guide", ["rest"]))
        self.assertEqual(D.title_of("x", ["# README", "rest"])[0], None)

    def test_plain_text_marks_no_title(self):
        self.assertEqual(D.plain("# Title\n\n## Part\ntext # 1"), "Title\n\nPart\ntext # 1")


if __name__ == "__main__":
    unittest.main()
