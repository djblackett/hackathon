"""Synthetic only. No documents or completed human reviews needed."""

import tempfile
import unittest
from pathlib import Path
import corpus
from unittest.mock import patch
from corpus import sha
from observe import variants
from sample import split, packet
from serve import validate
from analyse import human, METHODS


def fixture():
    rows = []
    items = []
    for i in range(3):
        row = dict(
            sample="representative",
            id=str(i),
            sha=sha(b""),
            format="txt",
            category="text",
            kind="missing",
            names=dict(zip(METHODS, ["École", "東京", "École", "Draft"])),
            pool=["École", "Draft"],
            accept=dict.fromkeys(METHODS, True),
            scores=dict.fromkeys(METHODS, 1),
            preview=("<script>alert(1)</script>" + "long " * 3000) if i == 0 else "",
            policy=dict(Action="accept"),
            parsed=True,
        )
        rows.append(row)
        with patch("sample.verify", return_value=b""):
            items.append(packet(row))
    return dict(version="synthetic", items=items), dict(version="synthetic", rows=rows)


def completed(name, queue):
    answers = {}
    for item in queue["items"]:
        answers[item["token"]] = dict(
            done=True,
            decision="rated",
            seconds=2,
            hashes=item["hashes"],
            grades=[4 if n != "Draft" else 1 for n in item["options"]],
            best=item["options"].index("東京"),
        )
    return dict(reviewer=name, answers=answers, count=30, version="synthetic", final="test only")


class TestReal(unittest.TestCase):
    def test_groups(self):
        rows = [
            dict(family=f, preview=t)
            for f, t in [("A", "x" * 520), ("B", "x" * 510), ("B", "y" * 510)]
        ]
        split(rows)
        self.assertEqual(len(set(r["group"] for r in rows)), 1)

    def test_spreadsheet_family(self):
        rows = [dict(family="NapierOne/" + f, preview="") for f in ("XLS", "XLSX")]
        split(rows)
        self.assertEqual(rows[0]["group"], rows[1]["group"])

    def test_corrupt_cache_and_private_network(self):
        with tempfile.TemporaryDirectory() as tmp:
            path = Path(tmp) / "x"
            path.write_bytes(b"untrusted")
            with self.assertRaises(ValueError):
                corpus.verify(path, sha(b"original"))
            with self.assertRaises(ValueError):
                corpus.verify(path, sha(path.read_bytes()), limit=3)
            with patch.object(corpus, "ROOT", Path(tmp) / ".m3-private"):
                with self.assertRaises(ValueError):
                    corpus.fetch()
            with self.assertRaises(ValueError):
                corpus.check("https://localhost/private")

    def test_variant(self):
        data = b"<title>Very specific example title</title>" + b"z" * 1000
        ref = dict(id=sha(data), format="html")
        out = dict((k, d) for k, s, d in variants(ref, data))
        self.assertEqual(out["missing"], data)
        self.assertEqual(len(out["stale"]), len(data))
        self.assertNotIn(b"specific", out["stripped"])

    def test_synthetic_reviews(self):
        queue, key = fixture()
        one, two = completed("a", queue), completed("b", queue)
        result = human(queue, key, [one, two])
        cohort = next(iter(result["by_reviewer"].values()))["a"]
        self.assertEqual(cohort["multiple"], 3)
        self.assertEqual(cohort["methods"]["logit"]["acceptable"], 0)
        self.assertEqual(cohort["methods"]["native"]["preferred"], 1)
        self.assertEqual(next(iter(result["agreement"].values()))["binary"], 1)
        with self.assertRaises(ValueError):
            human(queue, key, [one, one])
        with self.assertRaises(ValueError):
            validate(dict(one, final=None), queue, True)
        with self.assertRaises(ValueError):
            validate(dict(one, answers={}), queue, True)
        with self.assertRaises(ValueError):
            validate(dict(one, version="stale"), queue, True)
        next(iter(one["answers"].values()))["hashes"] = []
        with self.assertRaises(ValueError):
            validate(one, queue, True)


if __name__ == "__main__":
    unittest.main()
