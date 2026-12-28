"""Standard recognition accuracy of every candidate on the datasets' own labels.

    $PY -P evaluation/vision/zeroshot.py [tune|held]     prints JSON

Embedding models choose among the dataset's class names, using the same three
templates as the product. Classifiers use their own output layer. Also reports
how the wording of the prompt changes the result.
"""

import json
import sys
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
import models
from models import CACHE, DATA_NAMES, embed_text, manifest

TEMPLATES = ["a photo of {}.", "{}", "a picture showing {}."]
WORDINGS = {"three templates": TEMPLATES, "name only": ["{}"], "a photo of {}.": ["a photo of {}."], "This is a photo of {}.": ["This is a photo of {}."], "itap of {}.": ["itap of {}."]}


def outputs(name):
    return np.load(CACHE / (name.replace(":", "-") + ".npz"))["out"]


def unit(x):
    return x / np.linalg.norm(x, axis=1, keepdims=True)


known_text = {}


def text(name, phrases):
    """Prompt vectors, cached because loading the text half takes seconds. Ask
    for all phrases at once."""
    name = name.split(":")[0]  # reduced precision applies to the image half only
    path = CACHE / f"text-{name}.npz"
    known = known_text.setdefault(name, {})
    if not known and path.exists():
        known.update(np.load(path))
    new = sorted({p for p in phrases} - set(known))
    if new:
        known.update(zip(new, embed_text(name, new)))
        np.savez(path, **known)
    return np.stack([known[p] for p in phrases])


def classes(name, names, templates):
    v = text(name, [t.format(n) for n in names for t in templates]).reshape(len(names), len(templates), -1)
    return unit(v.mean(1))


def top(score, truth):
    order = np.argsort(-score, 1)
    return [round(float((order[:, :k] == truth[:, None]).any(1).mean()), 3) for k in (1, 5)]


def main(split="held"):
    rows = manifest()
    places = [l.split()[0][3:].replace("/", "-") for l in (models.MODELS / "places-r18/categories_places365.txt").read_text().splitlines()]
    words = DATA_NAMES.read_text().splitlines()
    out = {}
    for data, names, key in (("places", [p.replace("_", " ").replace("-", " ") for p in places], lambda r: places.index(r["scene"])), ("imagenet", words, lambda r: r["index"])):
        at = [i for i, r in enumerate(rows) if r["group"] == data and r["split"] == split]
        want = np.array([key(rows[i]) for i in at])
        o = out[data] = dict(pictures=len(at), classes=len(names), top1_top5={})
        for m in ("siglip2-b16", "siglip2-b32", "clip-b32", "tinyclip-8m"):
            o["top1_top5"][m] = top(unit(outputs(m)[at]) @ classes(m, names, TEMPLATES).T, want)
        for m in ["places-r18"] if data == "places" else ["mobilenetv4", "efficientnet-b0"]:
            o["top1_top5"][m] = top(outputs(m)[at], want)
        o["wording"] = {m: {k: top(unit(outputs(m)[at]) @ classes(m, names, t).T, want)[0] for k, t in WORDINGS.items()} for m in ("siglip2-b16", "clip-b32")}
    print(json.dumps(out, indent=1))


if __name__ == "__main__":
    main(*sys.argv[1:])
