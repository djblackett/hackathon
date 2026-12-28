"""Builds the label pack that the program embeds.

    $PY -P evaluation/vision/pack.py     after any change to vocabulary.json

A pack turns picture vectors into labels without the text half of the model
(1.1 GB). It holds one vector per concept, the calibration and the checksums of
the model files it was made for. Calibration uses tuning pictures only.
"""

import base64
import hashlib
import json
import sys
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
from decide import AT, BROAD, DEPICTS, FULL, IDS, UNSPOKEN, Labeler, concept_vectors, name, tuning
from models import MODELS, manifest
from truth import CONCEPTS

MODEL = "siglip2-b32:q4"
SOURCE = "https://huggingface.co/onnx-community/siglip2-base-patch32-256-ONNX/resolve/%s/onnx/"
REVISION = "7efccb86b5b6601bfe9e14326e1c11b40b68d44c"
FILES = [("siglip2-b32-256-q4.onnx", "vision_model_q4.onnx"), ("siglip2-b32-256.onnx", "vision_model.onnx")]
HERE = Path(__file__).resolve().parents[2] / "internal/vision"


def quantise(v):
    """One byte per axis. The largest value of each row sets its scale."""
    top = np.abs(v).max(1, keepdims=True)
    return np.round(v / top * 127).astype(np.int8)


def restore(q):
    v = q.astype(np.float32)
    return v / np.linalg.norm(v, axis=1, keepdims=True)


def build():
    rows = manifest()
    vectors = quantise(concept_vectors(MODEL))
    l = Labeler(MODEL, rows, tuning(rows), restore(vectors))
    files = []
    for name, source in FILES:
        b = (MODELS / "siglip2-b32-256" / source).read_bytes()
        files.append(dict(name=name, url=SOURCE % REVISION + source, bytes=len(b), sha256=hashlib.sha256(b).hexdigest()))
    raw = (HERE / "vocabulary.json").read_bytes()
    concepts = [{k: c[k] for k in ("id", "facet", "in", "name") if k in c} for c in CONCEPTS.values()]
    for c in concepts:
        c["use"] = "silent" if c["id"] in UNSPOKEN else "broad" if c["id"] in BROAD else None
        c["depicts"] = c["id"] in DEPICTS or None
    return dict(
        model="siglip2-base-patch32-256", vocabulary=json.loads(raw)["version"], vocabularySHA256=hashlib.sha256(raw).hexdigest(),
        files=files, side=256, mean=0.5, deviation=0.5, output="pooler_output", dimension=vectors.shape[1],
        weights=[round(float(w), 5) for w in l.weights], list=0.6, say=0.8,
        concepts=[{k: v for k, v in c.items() if v is not None} for c in concepts],
        background=[round(float(m), 5) for m in l.mean], vectors=base64.b64encode(vectors.tobytes()).decode())


# Invented pictures and what they resemble. The Go tests score the same vectors,
# which keeps both copies of the decision alike.
PICTURES = [
    dict(photo=1, cat=1.5), dict(photo=1, castle=1), dict(photo=1, cat=1.8, library=1.5), dict(photo=1, bed=1, bedroom=1.2), dict(chart=1.2, skyline=0.6), dict(website=1.2, laptop=0.7),
    dict(painting=1.4, horse=1.8), dict(photo=1, indoor=1), dict(photo=0.3, dog=0.3, beach=0.3, wine=0.3, chart=0.3), dict(photo=0.2), dict(photo=0.8, logo=0.9, tulip=1),
]


def golden(p):
    q = restore(np.frombuffer(base64.b64decode(p["vectors"]), np.int8).reshape(-1, p["dimension"]))
    l = object.__new__(Labeler)
    l.tree, l.vectors, l.mean, l.weights = FULL, q, np.array(p["background"]), np.array(p["weights"])
    alike = q @ q.T
    alike -= alike.mean(0)
    solve = np.linalg.pinv(q)
    rest = np.random.default_rng(1).normal(size=q.shape[1])
    rest -= solve @ (q @ rest)  # resembles nothing in the vocabulary
    out = []
    for m in PICTURES:
        # An average picture, moved towards each concept as far as real ones are.
        v = solve @ (l.mean + 0.45 * sum(w * alike[AT[i]] for i, w in m.items()))
        v = v + rest / np.linalg.norm(rest) * np.sqrt(1 - v @ v)
        v = quantise(v[None])
        s = l.scores(restore(v))[0]
        said, grade = name(s)
        shown = [int(j) for j in np.argsort(-s)[:5]] + [AT["object"], AT["nature"]]
        out.append(dict(like=m, description=" ".join(CONCEPTS[c]["name"] for c, _ in said), grade=grade.replace("none", ""), scores={IDS[j]: round(float(s[j]), 4) for j in shown}, vector=base64.b64encode(v.tobytes()).decode()))
    return out


if __name__ == "__main__":
    out, p = HERE / "pack.json", build()
    lines = [json.dumps(k) + ": " + ("[\n  " + ",\n  ".join(json.dumps(c, ensure_ascii=False) for c in v) + "\n ]" if k == "concepts" else json.dumps(v)) for k, v in p.items()]
    out.write_text("{\n " + ",\n ".join(lines) + "\n}\n")
    print(out, out.stat().st_size, "weights", p["weights"])
    answers = HERE / "testdata/golden.json"
    answers.parent.mkdir(exist_ok=True)
    answers.write_text("[\n " + ",\n ".join(json.dumps(g) for g in golden(p)) + "\n]\n")
