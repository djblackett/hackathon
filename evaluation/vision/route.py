"""When to look at a picture, and the published results.

    $PY -P evaluation/vision/route.py run       # needs tesseract and pdftoppm
    $PY -P evaluation/vision/route.py publish   # writes evaluation/results/m4b-2.json

"run" times the program with different rules, one after another. "names" (see
names/main.go) then picks each file's best unified name.
"""

import json
import os
import random
import subprocess
import sys
import time
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-vision"
OUT = WORK / "route"
WEB = [str(WORK / "files" / g) for g in ("webp-m3a", "web-m4a")]
HELD = [str(OUT / "held")]
SAMPLE = dict(coco=80, oi=80, places=80, imagenet=40, rvl=30, web=30, app=30, diagram=15, chart=15)
GPU = ["--vision-dir", str(WORK / "install-gpu"), "--device", "cuda", "--batch", "32"]
CPU = ["--vision-dir", str(WORK / "install"), "--device", "cpu"]
RULES = {
    "text only": ["ocr"],
    "vision only": ["vision", *GPU],
    "both on every picture": ["vision", "--ocr", "--always", *GPU],
    "vision when nothing else names it": ["vision", "--ocr", *GPU],
    "vision when nothing else names it, CPU": ["vision", "--ocr", *CPU],
}


def sample():
    """400 held-out pictures under names that say nothing about them."""
    (OUT / "held").mkdir(parents=True, exist_ok=True)
    rows = [r for r in json.loads((WORK / "manifest.json").read_text()) if r["split"] == "held"]
    rng = random.Random(42002)
    for g, n in SAMPLE.items():
        for r in rng.sample([r for r in rows if r["group"] == g], n):
            to = OUT / "held" / (g + "__" + os.path.basename(r["path"]))
            if not to.exists():
                os.link(WORK / r["path"], to)


def run():
    sample()
    out = {}
    for place, paths in (("web", WEB), ("held", HELD)):
        for rule, args in RULES.items():
            start = time.perf_counter()
            raw = subprocess.run([WORK / "bin/recovername", *args, "--workers", "6", "--json", *paths], check=True, capture_output=True).stdout
            took = time.perf_counter() - start
            names = subprocess.run([WORK / "bin/names"], input=raw, check=True, capture_output=True).stdout
            out.setdefault(place, {})[rule] = dict(seconds=round(took, 1), files=json.loads(names))
    (OUT / "runs.json").write_text(json.dumps(out))


def summary(files, before):
    seen = [f for f in files if f.get("source", "").startswith("vision")]
    return dict(files=len(files), without_a_name=sum(not f["pool"] for f in files), pictures_looked_at=sum(f["looked"] for f in files),
                named_by_vision=len(seen), **Counter(f["grade"] for f in seen), accepted=sum(f["action"] == "accept" for f in files),
                earlier_best_names_changed=sum(before[f["path"]]["pool"] > 0 and before[f["path"]].get("name") != f.get("name") for f in files))


# One person's quick look at small copies, by the assistant that wrote this
# milestone. It is not a human rating and must not be used as one.
LOOKED = {
    "who": "the assistant that built this, from thumbnails; not human-verified",
    "webp-m3a": {"suggestions": 35, "fair": 26, "doubtful": 4, "wrong at least in part": 5},
    "web-m4a": {"suggestions": 48, "fair": 28, "doubtful": 7, "wrong at least in part": 13, "note": "random sample of 185"},
    "held, where no dataset label decides": {"suggestions": 72, "fair": 53, "doubtful": 5, "wrong at least in part": 14, "note": "random sample of 794"},
}


def publish():
    read = lambda n: json.loads((WORK / n).read_text())
    runs, routing = read("route/runs.json"), {}
    for place, groups in (("web", ("webp-m3a", "web-m4a")), ("held", ("held",))):
        before = {f["path"]: f for f in runs[place]["text only"]["files"]}
        for rule, r in runs[place].items():
            for g in groups:
                routing.setdefault(g, {})[rule] = summary([f for f in r["files"] if "/" + g + "/" in f["path"]], before)
            routing.setdefault("seconds", {}).setdefault(place, {})[rule] = r["seconds"]
    pack = json.loads((ROOT / "internal/vision/pack.json").read_text())
    rows = read("manifest.json")
    result = dict(version="m4b2-1", model=dict(name=pack["model"], files=pack["files"]), concepts=len(pack["concepts"]), weights=pack["weights"],
                  corpus={s: dict(Counter(r["group"] for r in rows if r["split"] == s)) for s in sorted({r["split"] for r in rows})},
                  zero_shot=read("zeroshot.json"), quality=read("eval.json"), routing=routing, looked_at=LOOKED,
                  performance=dict(read("perf.json"), end_to_end=read("batches.json")))
    text = json.dumps(result, indent=1) + "\n"
    if str(Path.home()) in text or ".m3-vision/files" in text:
        raise SystemExit("the results would contain local paths")
    (ROOT / "evaluation/results/m4b-2.json").write_text(text)


if __name__ == "__main__":
    {"run": run, "publish": publish}[sys.argv[1]]()
