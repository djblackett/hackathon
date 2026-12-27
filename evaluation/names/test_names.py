"""Offline checks for evaluation integrity. No document probe required."""

import tempfile
import unittest
from pathlib import Path

import model
from run_names import cases, score


class EvaluationTest(unittest.TestCase):
    def test_private_cases(self):
        with tempfile.TemporaryDirectory() as d:
            root = Path(d)
            fields = Path(__file__).with_name("cases.tsv").read_text().splitlines()[0]
            labels = root / "cases.tsv"
            labels.write_text(
                fields + "\tprovenance\texample\n"
                "dev\ta\tminutes\ttxt\tboard meeting\tannual\treceipt\t1.txt\tsynthetic\tannual-board-meeting.txt\n"
                "test\tb\tcontract\ttxt\tlease contract\torchard\tinvoice\t2.txt\tsynthetic\torchard-lease-contract.txt\n"
            )
            (root / "1.txt").write_text("Annual Board Meeting 2023")
            other = root / "2.txt"
            other.write_text("Orchard Lease Contract")
            rows = list(cases(root))
            r = rows[0][0]
            self.assertTrue(score(r, "Board-meeting-annual")["good"])
            self.assertFalse(score(r, "Board-meeting-receipt")["good"])
            self.assertFalse(score(r, "Meeting")["good"])
            other.write_text("Annual Board Meeting 2024")
            with self.assertRaises(ValueError):
                list(cases(root))
            other.write_text("Annual Board Meeting 2023")
            with self.assertRaises(ValueError):
                list(cases(root))
            other.write_text("Orchard Lease Contract")
            labels.write_text(labels.read_text().replace("test\tb\t", "test\ta\t"))
            with self.assertRaises(ValueError):
                list(cases(root))

    def test_fit_ignores_evaluation_labels(self):
        data = [
            (
                {"split": part, "good": part == "dev"},
                {"ranked": [{"Base": "alpha", "Features": {"phrase": 1}}]},
            )
            for part in ("dev", "cal", "test")
        ]

        def dev_only(r, phrase):
            self.assertEqual(r["split"], "dev")
            return r

        self.assertEqual(model.fit(data, dev_only), model.fit(data[:1], dev_only))


if __name__ == "__main__":
    unittest.main()
