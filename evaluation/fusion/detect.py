"""Would knowing where things are choose a better subject?

    .m3-vision/venv/bin/python -P evaluation/fusion/detect.py

Replays the cached SigLIP 2 and RF-DETR Nano outputs of M4b.2; no model runs.
Rules are chosen on the tuning split and reported on the held-out one. Only the
COCO pictures say how large each thing is, so "main thing" is judged there.
"""

import importlib.util
import json
import sys
from collections import Counter
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parents[1] / "vision"))
import truth as T
from decide import FULL, IDS, Labeler, concept_vectors, name, tuning
from pack import MODEL, quantise, restore
from zeroshot import outputs

# Loaded by path, because evaluate.py exists beside this file too.
_spec = importlib.util.spec_from_file_location("vision_evaluate", Path(__file__).resolve().parents[1] / "vision/evaluate.py")
E = sys.modules[_spec.name] = importlib.util.module_from_spec(_spec)
_spec.loader.exec_module(E)

CONCEPTS, AT = T.CONCEPTS, E.AT
SUBJECT = {i for i in IDS if CONCEPTS[i]["facet"] == "subject"}
CLASSES = "person,bicycle,car,motorcycle,airplane,bus,train,truck,boat,traffic light,fire hydrant,stop sign,parking meter,bench,bird,cat,dog,horse,sheep,cow,elephant,bear,zebra,giraffe,backpack,umbrella,handbag,tie,suitcase,frisbee,skis,snowboard,sports ball,kite,baseball bat,baseball glove,skateboard,surfboard,tennis racket,bottle,wine glass,cup,fork,knife,spoon,bowl,banana,apple,sandwich,orange,broccoli,carrot,hot dog,pizza,donut,cake,chair,couch,potted plant,bed,dining table,toilet,tv,laptop,mouse,remote,keyboard,cell phone,microwave,oven,toaster,sink,refrigerator,book,clock,vase,scissors,teddy bear,hair drier,toothbrush".split(",")
FOUND = {a for n in CLASSES for i in T.COCO.get(n, []) for a in T.above(i)}


VAGUE = {"people", "object", "household", "event", "clothing", "table-furniture"}
RULES = ("veto unseen", "largest seen thing", "second label", "second seen thing")


def ids_of(class_name):
    return {a for i in T.COCO.get(class_name, []) for a in T.above(i)}


def boxes(row, least):
    """Concepts the detector sees, with the largest share of the picture."""
    out = {}
    for score, label, x0, y0, x1, y1 in row:
        if score >= least:
            area = max(0, x1 - x0) * max(0, y1 - y0)
            for i in ids_of(CLASSES[int(label)]):
                out[i] = max(out.get(i, 0), float(area))
    return out


def second(p, first, least):
    """Another certain subject that is neither kind nor part of the first."""
    best = None
    for j, i in enumerate(IDS):
        if i in SUBJECT and p[j] >= least and i not in T.above(first) and first not in T.above(i) and i not in VAGUE:
            if len([k for k in FULL.sub[j] if p[k] >= least]) == 1 and (best is None or p[j] > p[AT[best]]):
                best = i
    return best


def rules(p, d):
    said = [i for i, _ in name(p)[0]]
    main = next((i for i in said if i in SUBJECT), None)
    out = {"shipped": said}
    if main is None:
        out.update({k: said for k in RULES})
        return out, main
    seen, sure = boxes(d, 0.1), boxes(d, 0.4)
    # A class the detector knows but cannot find anywhere is doubtful.
    out["veto unseen"] = [i for i in said if not (i == main and i in FOUND and i not in seen)]
    accepted = {i: a for i, a in sure.items() if i in SUBJECT and p[AT[i]] >= 0.8 and not any(k != i and i in T.above(k) and p[AT[k]] >= 0.8 for k in sure)}
    swap = main
    if accepted and sure.get(main, 0) < 0.5 * max(accepted.values()):
        swap = max(accepted, key=accepted.get)
    out["largest seen thing"] = [swap if i == main else i for i in said]
    big = {i: a for i, a in boxes(d, 0.5).items() if a >= 0.1 and i in SUBJECT and i not in VAGUE and i not in T.above(main) and main not in T.above(i)}
    leaf = {i: a for i, a in big.items() if not any(k != i and i in T.above(k) for k in big)}
    for k, s in (("second label", second(p, main, 0.8)), ("second seen thing", max(leaf, key=leaf.get, default=None))):
        out[k] = said[: said.index(main) + 1] + ([s] if s else []) + said[said.index(main) + 1 :]
    return out, main


def measure(at, p, d, y):
    tally, extra, main = {}, {}, {}
    for i in at:
        out, first = rules(p[i], d[i])
        big = None
        if E.rows[i]["group"] == "coco" and E.rows[i]["objects"]:
            o = max(E.rows[i]["objects"], key=lambda o: o["box"][2] * o["box"][3])
            big = ids_of(o["name"])
        for k, said in out.items():
            tally.setdefault(k, Counter())[E.verdict(said, i, y)] += 1
            if k.startswith("second") and len(said) > len(out["shipped"]):
                new = next(c for c in said if c not in out["shipped"])
                extra.setdefault(k, Counter())[{1: "right", -1: "wrong", 0: "unjudged"}[int(y[i, AT[new]])]] += 1
            if big and first:
                s = next((c for c in said if c in SUBJECT), None)
                main.setdefault(k, Counter())["none" if s is None else "main thing" if s in big else "something else"] += 1
    return dict(names=tally, added_labels=extra, coco_subject=main)


def results():
    base = Labeler(MODEL, E.rows, tuning(E.rows), restore(quantise(concept_vectors(MODEL))))
    p, d = base.scores(outputs(MODEL)), np.load(Path(__file__).resolve().parents[2] / ".m3-vision/cache/rfdetr-n.npz")["out"]
    return dict(tune=measure(E.TUNE, p, d, E.JUDGED), held=measure(E.HELD, p, d, E.JUDGED))


if __name__ == "__main__":
    r = results()
    print(json.dumps(r[sys.argv[1]] if len(sys.argv) > 1 else r, indent=1))
