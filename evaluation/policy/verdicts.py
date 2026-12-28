"""Scores M5c. Every method gives one name per file, and all are judged alike.

Pictures are compared with captions, classes, scenes and labels that people
published with the datasets (evaluation/look), pages with the headings printed
on them (evaluation/fusion). Verdicts:

  right    it names the subject, or a heading of the page
  wrong    it names something that people ruled out, or words not on the page
  unknown  the annotations do not say
  none     no name was given

No model judges an answer, and nobody has rated how useful a name is.
"""

import importlib.util
import json
import sys
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-policy"


def load(name, path):
    spec = importlib.util.spec_from_file_location(name, path)
    module = importlib.util.module_from_spec(spec)
    spec.loader.exec_module(module)
    return module


fusion = load("fusion_score", ROOT / "evaluation/fusion/score.py")
matches, supported = fusion.matches, fusion.supported

look = load("look_evaluate", ROOT / "evaluation/look/evaluate.py")
# Words that are true of thousands of files. A name of these alone is generic.
BROAD = set("photo picture image screenshot website app document page letter form chart diagram map table invoice receipt animal vehicle food building person people landscape object sign".split())


class Answers:
    """What is known about the files of one split."""

    def __init__(self, split):
        self.pictures, self.pages = {}, {}
        for f in {"tune": ["dev"], "held": ["held"]}[split]:
            for c in json.loads((ROOT / f".m3-vlm/cases/{f}.json").read_text()):
                self.pictures[c["source"].split("/hackathon/")[1]] = (c["stratum"], look.Truth(c))
        for r in json.loads((ROOT / ".m3-ocr/manifest.json").read_text()):
            if any(h.strip() for h in r.get("headings") or []):
                text = " ".join([*r["headings"], r.get("text") or " ".join(w["text"] for w in r.get("words") or [])])
                self.pages[".m3-ocr/" + r["path"]] = ("altered page" if "alteration" in r else "page", r, text)

    def kind(self, path):
        if path in self.pictures:
            return self.pictures[path][0]
        if path in self.pages:
            return self.pages[path][0]
        for part, kind in (("webp-m3a", "WebP of M3a"), ("/m3a/", "without extension"), ("damaged", "damaged document"), ("hostile", "hostile document")):
            if part in path:
                return kind
        return "other document"

    def judge(self, path, name):
        if not name:
            return "none"
        if path in self.pictures:
            return self.pictures[path][1].judge(name)
        if path in self.pages:
            _, r, text = self.pages[path]
            if any(matches(name, h, r.get("reference", "")) for h in r["headings"]):
                return "right"
            return "wrong" if supported(name, text) < 0.5 else "unknown"
        return "unknown"

    def more(self, path, name, than):
        """Words of a name that people's descriptions support and another name lacks."""
        if path not in self.pictures or not name:
            return 0
        have = look.words(than or "")
        return sum(not any(look.meet(w, x) for x in have) for w in self.pictures[path][1].supported(name))


def from_suggest(report):
    """Names of "recovername suggest --json"."""
    return {f["path"]: dict(name=f["name"].get("suggested", ""), level=f["name"]["levelName"], basis="") for f in report["files"]}


def from_escalate(report, before):
    """M5b's answers in place of the names of M4c, as a person would see them."""
    out = {}
    for f in report["files"]:
        new = (f.get("answer") or {}).get("name", "")
        old = before[f["path"]]
        out[f["path"]] = dict(name=new, level="descriptive" if len(look.words(new)) > 1 else "category", basis="model") if new else old
    return out


def from_analyze(report):
    out = {}
    for f in report["files"]:
        p = f["proposal"]
        out[f["path"]] = dict(name=p.get("name", ""), level=p["level"], basis=p.get("basis", ""), review=p["review"], finding=f["finding"], conflicts=len(p.get("conflicts") or []))
    return out


def table(answers, names, baseline):
    """Counts for one method. Files without annotations count for coverage only."""
    out = dict(files=len(names), named=0, levels=Counter(), basis=Counter(), pictures=Counter(), pages=Counter(), improved=0, harmed=0, newly_wrong=0)
    for path, n in names.items():
        old = baseline[path]["name"]
        verdict, was = answers.judge(path, n["name"]), answers.judge(path, old)
        out["named"] += bool(n["name"])
        out["levels"][n["level"]] += 1
        if n["basis"]:
            out["basis"][n["basis"]] += 1
        if path in answers.pictures:
            out["pictures"][verdict] += 1
        elif path in answers.pages:
            out["pages"][verdict] += 1
        changed = n["name"] != old
        out["improved"] += changed and verdict == "right" and (was != "right" or answers.more(path, n["name"], old) > 0)
        out["harmed"] += changed and was == "right" and verdict != "right"
        out["newly_wrong"] += changed and was != "wrong" and verdict == "wrong"
    return {k: dict(sorted(v.items())) if isinstance(v, Counter) else v for k, v in out.items()}
