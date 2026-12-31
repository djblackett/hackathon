"""Tests the parts of measure.py and corpus.py that decide what counts as right."""

import sys
import unittest
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import corpus as C  # noqa: E402
import measure as M  # noqa: E402


class Truth(unittest.TestCase):
    def test_no_project_is_in_both_halves(self):
        self.assertFalse(set(C.PACKAGES["dev"]) & set(C.PACKAGES["held"]))
        self.assertFalse(set(C.PROJECTS["dev"]) & set(C.PROJECTS["held"]))

    def test_components_join_chains(self):
        got = sorted(map(sorted, M.components([("a", "b"), ("b", "c"), ("x", "y")])))
        self.assertEqual(got, [["a", "b", "c"], ["x", "y"]])

    def test_digest_takes_text_and_bytes(self):
        self.assertEqual(M.digest("a"), M.digest(b"a"))
        self.assertEqual(M.digest("a"), C.digest(b"a"))


if __name__ == "__main__":
    unittest.main()
