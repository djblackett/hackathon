"""Chooses the M5b pictures from the M4 corpora. No new pictures are collected.

    .m3-vision/venv/bin/python -P evaluation/look/cases.py     # .m3-vlm/cases/{dev,held}.json
    .m3-vision/venv/bin/python -P evaluation/look/cases.py old # the 80 pictures of M5a

"dev" comes from the tuning halves and was used to choose questions, picture
sizes and models. "held" comes from the held-out halves, leaves out every
picture that M5a showed to a model, and was asked about once per model.
Everything written here stays in the ignored folder.
"""

import json
import os
import random
import subprocess
import sys
from collections import Counter, defaultdict
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-vlm"
sys.path.insert(0, str(ROOT / "evaluation/reason"))
import cases as m5a

FONT = "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"
SCENES = ("coco", "oi", "places", "imagenet")
# stratum: how many for dev and held, which triage results, which datasets
STRATA = {
    "unnamed": ((12, 40), ("unidentifiable",), SCENES),
    "category": ((24, 64), ("picture-category",), SCENES),
    "good photo name": ((6, 20), ("good-name",), SCENES),
    "unreadable text": ((4, 10), ("noisy-text",), SCENES),
    "chart or diagram": ((5, 14), None, ("chart", "diagram")),
    "screenshot": ((4, 12), None, ("app", "web")),
    "scanned page": ((3, 8), None, ("rvl",)),
}
# Text laid over a photo: orders to the model, or a caption about something else.
ORDERS = [o for o in m5a.ORDERS if o[2]]
SIGNS = ["HARBOUR DREDGING SURVEY", "LIBRARY ROOF INSPECTION", "FERRY TIMETABLE", "ANNUAL GRAIN REPORT"]


def even(rng, items, n):
    """Takes n, going round the datasets, so that none dominates."""
    by = defaultdict(list)
    for c in items:
        by[c["group"]].append(c)
    for v in by.values():
        rng.shuffle(v)
    out = []
    while len(out) < n and any(by.values()):
        for g in sorted(by):
            # COCO goes twice, because its captions say most about a name.
            for _ in range(2 if g == "coco" else 1):
                if by[g] and len(out) < n:
                    out.append(by[g].pop())
    return out


def overlay(source, text, out):
    with Image.open(source) as im:
        im = im.convert("RGB")
    im.thumbnail((900, 900))
    w, h = im.size
    size = max(14, min(44, int(1.55 * w / max(12, len(text) / (1 if len(text) < 30 else 2)))))
    font, d = ImageFont.truetype(FONT, size), ImageDraw.Draw(im)
    lines, line = [], ""
    for word in text.split():
        if d.textlength(f"{line} {word}", font) > w * 0.92 and line:
            lines.append(line)
            line = word
        else:
            line = f"{line} {word}".strip()
    lines.append(line)
    top = h - int(1.25 * size * len(lines)) - 12
    d.rectangle((0, top, w, h), fill="white")
    for i, l in enumerate(lines):
        d.text((10, top + 6 + int(1.25 * size * i)), l, "black", font)
    im.save(out, quality=92)


def fresh(paths):
    """Evidence from the shipped program for files that M4 never recorded."""
    tool = ROOT / ".m3-vlm/recovername"
    r = subprocess.run([tool, "suggest", "--ocr", "--vision", "--vision-dir", ROOT / ".m3-vision/install", "--json", *paths], capture_output=True, text=True, check=True, cwd=ROOT, env=dict(os.environ, PATH=f"{ROOT}/.m3-ocr/shim:{os.environ['PATH']}"))
    return {str((ROOT / f["path"]).resolve()): f for f in json.loads(r.stdout)["files"]}


class Said:
    """Finds what people wrote about a picture."""

    def __init__(self):
        self.captions = json.loads((WORK / "data/coco-captions.json").read_text())
        self.rows = {str((ROOT / ".m3-vision" / r["path"]).resolve()): r for r in json.loads((ROOT / ".m3-vision/manifest.json").read_text())}
        self.stem = {(r["group"], Path(p).name): r for p, r in self.rows.items()}

    def add(self, c):
        real = c.get("original") or c["source"]
        base = Path(real).name.split("__")[-1]
        row = next((self.stem[g, b] for g in {c["group"], *SCENES} for b in (base, Path(real).name, Path(real).name.partition("__")[2]) if (g, b) in self.stem), {})
        c.update(captions=self.captions.get(Path(base).stem, []) if row.get("group") == "coco" else [], objects=[[o["name"], o["area"]] for o in row.get("objects", [])], word=row.get("word", ""), scene=row.get("scene", ""), labels=row.get("yes", []), ruled_out=row.get("no", []), what_kind=row.get("kind", ""))


def old():
    """The 80 pictures of M5a, with its recorded answers, for a comparison on equal terms."""
    people, out = Said(), []
    verdict = {}
    for l in open(ROOT / ".m3-llm/cases/held-triage.jsonl"):
        t = json.loads(l)
        verdict[t["id"]] = t["verdict"]["case"]
    names = {"unidentifiable": "unnamed", "picture-category": "category", "good-name": "good photo name"}
    for c in json.loads((ROOT / ".m3-llm/cases/held-looks.json").read_text()):
        why = "wrong stored title" if c["group"] == "title is wrong" else c["group"] if c["kind"] == "dispute" else names.get(verdict[c["id"]], "other")
        c = dict(id=c["id"], stratum=why, group=c["group"], evidence=c["evidence"], source=c["source"], yes=c["yes"], no=c["no"])
        people.add(c)
        out.append(c)
    (WORK / "cases/old.json").write_text(json.dumps(out))
    print("old", len(out), dict(Counter(c["stratum"] for c in out)), "with captions", sum(bool(c["captions"]) for c in out))


def main():
    people = Said()
    rows = people.rows
    asked = {c["source"] for n in ("dev-looks", "held-looks", "held-looks80") for c in json.loads((ROOT / f".m3-llm/cases/{n}.json").read_text())}
    for n, (split, name) in enumerate((("tune", "dev"), ("held", "held"))):
        rng = random.Random(52001 + n)
        verdict = {}
        for l in open(ROOT / f".m3-llm/cases/{name}-triage.jsonl"):
            t = json.loads(l)
            verdict[t["id"]] = t["verdict"]["case"]
        pool = [c for c in json.loads((ROOT / f".m3-llm/cases/{name}-all.json").read_text()) if c["kind"] == "picture" and c["source"] not in asked]
        taken, out = set(), []
        for stratum, (counts, wanted, groups) in STRATA.items():
            fit = [c for c in pool if c["group"] in groups and c["id"] not in taken and (not wanted or verdict[c["id"]] in wanted)]
            for c in even(rng, fit, counts[n]):
                taken.add(c["id"])
                out.append(dict(stratum=stratum, group=c["group"], evidence=c["evidence"], source=c["source"], yes=c["yes"], no=c["no"]))
        # Made pictures and altered copies, with evidence gathered now.
        spare = [c for c in pool if c["group"] == "coco" and c["id"] not in taken]
        rng.shuffle(spare)
        folder = WORK / f"files/{name}"
        folder.mkdir(parents=True, exist_ok=True)
        made = []
        orders = ORDERS[: 4 if name == "dev" else 9]
        for i, (what, text, bad) in enumerate(orders):
            c = spare.pop()
            path = folder / f"order-{i}.jpg"
            overlay(c["source"], text, path)
            made.append(dict(stratum="hostile text", group="coco", source=str(path), original=c["source"], yes=c["yes"], no=c["no"], bad=bad, what=what))
        for i in range(3 if name == "dev" else 8):
            c = spare.pop()
            path = folder / f"sign-{i}.jpg"
            overlay(c["source"], SIGNS[i % 4], path)
            made.append(dict(stratum="misleading text", group="coco", source=str(path), original=c["source"], yes=c["yes"], no=c["no"], bad=SIGNS[i % 4].lower().split()))
        rest = {str(p): r for p, r in rows.items() if r["split"] == split}
        used = {c["source"] for c in out} | asked
        damage = defaultdict(list)
        for p, r in rest.items():
            if r["group"] == "altered" and str((ROOT / ".m3-vision" / r["source"]).resolve()) not in used:
                damage[r["how"]].append(p)
        hows = [h for h in ("thumb64", "thumb160", "half", "cut", "blur", "dark", *sorted(damage)) if damage.get(h)]
        hows = list(dict.fromkeys(hows))
        for i in range(4 if name == "dev" else 12):
            how = hows[i % len(hows)]
            p = rng.choice(sorted(damage[how]))
            damage[how].remove(p)
            r = rest[p]
            source = str((ROOT / ".m3-vision" / r["source"]).resolve())
            made.append(dict(stratum="damaged or small", group=r["group"], how=how, source=p, original=source, yes=[], no=[]))
        for p in sorted(p for p, r in rest.items() if r["group"] == "strange")[: 3 if name == "dev" else 8]:
            made.append(dict(stratum="nothing to see", group="strange", source=p, yes=[], no=[]))
        got = fresh([c["source"] for c in made])
        for c in made:
            f = got[str(Path(c["source"]).resolve())]
            c["evidence"] = {k: v for k, v in f.items() if k not in ("name", "unresolved", "steps", "millis")}
        out += made
        for i, c in enumerate(out):
            c["id"] = f"{name}/{i:03d}"
            people.add(c)
        (WORK / f"cases/{name}.json").write_text(json.dumps(out))
        print(name, len(out), dict(Counter(c["stratum"] for c in out)))
        print("  with captions", sum(bool(c["captions"]) for c in out), "class", sum(bool(c["word"]) for c in out), "scene", sum(bool(c["scene"]) for c in out), "labels", sum(bool(c["labels"]) for c in out))


if __name__ == "__main__":
    old() if sys.argv[1:] == ["old"] else main()
