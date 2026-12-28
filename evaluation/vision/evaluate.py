"""Held-out quality of labels and descriptions, printed as JSON.

    $PY -P evaluation/vision/evaluate.py PROGRAM_OUTPUT.json

PROGRAM_OUTPUT is `recovername vision --always --json .m3-vision/files`. It is
used wherever the product itself is judged. Everything else compares models on
their cached outputs. Calibration uses the tuning split, results the held one.

A label is right or wrong only where a dataset says so. "Unjudged" labels are
neither, and nobody has looked at them.
"""

import json
import sys
from collections import Counter
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
import corpus
import models
import truth as T
from decide import AT, FULL, IDS, Labeler, Tree, concept_vectors, features, fit, known, name, tuning
from pack import MODEL, quantise, restore
from truth import CONCEPTS, above
from zeroshot import outputs, unit

rows = models.manifest()
JUDGED, GUESSED = known(rows), known(rows, True)
TUNE = tuning(rows)
HELD = [i for i, r in enumerate(rows) if r["split"] == "held" and r["group"] not in ("altered", "strange")]
FACET = np.array([CONCEPTS[i]["facet"] for i in IDS])
BY_NAME = {}
for _i, _c in CONCEPTS.items():
    BY_NAME.setdefault(_c["name"], []).append(_i)
share = lambda a, b: round(a / b, 3) if b else None


def precision_at(score, y):
    """Average precision over confirmed and ruled-out labels."""
    order = np.argsort(-score)
    hit = y[order] > 0
    return float((np.cumsum(hit) / np.arange(1, len(hit) + 1))[hit].mean()) if hit.any() else np.nan


def labels(p, at, y=JUDGED, least=0.6):
    """Multi-label figures over every label a dataset judged."""
    s, t = p[at], y[at]
    yes, no, said = t > 0, t < 0, s >= least
    right, wrong, missed = int((said & yes).sum()), int((said & no).sum()), int((~said & yes).sum())
    per = [precision_at(s[t[:, j] != 0, j], t[t[:, j] != 0, j]) for j in range(s.shape[1]) if yes[:, j].sum() >= 3 and no[:, j].sum() >= 3]
    a, b = share(right, right + wrong), share(right, right + missed)
    return dict(precision=a, recall=b, f1=round(2 * a * b / (a + b), 3), mean_average_precision=round(float(np.nanmean(per)), 3), concepts=len(per), labels_per_picture=round(float(said.sum(1).mean()), 1))


def verdict(said, i, y):
    v = [y[i, AT[c]] for c in said]
    return "nothing" if not v else "wrong" if -1 in v else "right" if 1 in v else "unjudged"


def product(path):
    """What the program itself said, keyed by corpus path."""
    out = {}
    for f in json.loads(Path(path).read_text())["files"]:
        v = f.get("visual") or {}
        out[f["path"].split(".m3-vision/")[-1]] = v
    return out


def said_in(v, p, i):
    """Concept ids behind a description. Names shared by two concepts are
    resolved by the kind of label."""
    kind = {"category": "medium", "object": "subject", "scene": "scene"}
    ids = []
    text = v.get("description", "")
    found = {(l["label"], kind[l["kind"]]) for l in v.get("inferences", [])}
    for part, _ in name(p[i])[0]:
        ids.append(part)
    if " ".join(CONCEPTS[c]["name"] for c in ids) == text:
        return ids
    # Decoders differ slightly, so rebuild from the program's own labels.
    rest, ids = text, []
    while rest:
        best = max((n for n in BY_NAME if rest == n or rest.startswith(n + " ")), key=len, default=None)
        if best is None:
            raise ValueError(text)
        options = BY_NAME[best]
        ids.append(next((c for c in options if (best, CONCEPTS[c]["facet"]) in found), options[0]))
        rest = rest[len(best) :].strip()
    return ids


def descriptions(out, p, at, y):
    c, grades = Counter(), Counter()
    for i in at:
        v = out[rows[i]["path"]]
        ids = said_in(v, p, i)
        c[verdict(ids, i, y)] += 1
        grades[v.get("grade") or "none"] += 1
    n = len(at)
    return dict(pictures=n, **{k: c[k] for k in ("right", "wrong", "unjudged", "nothing")}, right_when_judged=share(c["right"], c["right"] + c["wrong"]), descriptive=grades["descriptive"], generic=grades["generic"])


def groups(at):
    out = {}
    for i in at:
        out.setdefault(rows[i]["group"], []).append(i)
    return out


def calibration(p, at, y):
    s, t = p[at].ravel(), y[at].ravel()
    s, t = s[t != 0], t[t != 0] > 0
    out = []
    for lo in (0, 0.2, 0.4, 0.6, 0.7, 0.8, 0.9):
        hi = {0.6: 0.7, 0.7: 0.8, 0.8: 0.9, 0.9: 1.01}.get(lo, lo + 0.2)
        k = (s >= lo) & (s < hi)
        out.append(dict(score=f"{lo}-{min(hi, 1):.1f}", labels=int(k.sum()), predicted=round(float(s[k].mean()), 2), observed=round(float(t[k].mean()), 2)))
    return out


def hierarchy(p, at):
    """Where the best leaf is wrong, does backing off to a parent help?"""
    c = Counter()
    for i in at:
        for facet in ("subject", "scene", "medium"):
            k = [j for j in np.nonzero(FACET == facet)[0] if len(FULL.sub[j]) == 1]
            if not (GUESSED[i, FACET == facet] > 0).any():
                continue
            j = k[int(p[i, k].argmax())]
            c["pictures"] += 1
            if GUESSED[i, j] > 0:
                c["best leaf right"] += 1
            elif GUESSED[i, j] < 0:
                c["best leaf wrong"] += 1
                up = [a for a in above(IDS[j]) if p[i, AT[a]] >= 0.8]
                v = GUESSED[i, AT[up[0]]] if up else None
                c["  then " + ("abstained" if v is None else "a broader label was right" if v > 0 else "still wrong" if v < 0 else "unjudged")] += 1
    return dict(c)


def sizes():
    """The same pictures with fewer concepts to choose from. Accuracy is that of
    top-level concepts, which every vocabulary contains."""
    out = {}
    roots = [j for j, i in enumerate(IDS) if len(above(i)) == 1]
    for label, keep in (("top level", lambda d: d == 1), ("two levels", lambda d: d <= 2), ("complete", lambda d: True)):
        ids = [i for i in IDS if keep(len(above(i)))]
        l = Labeler(MODEL, rows, TUNE, tree=Tree(ids))
        p = np.full((len(rows), len(IDS)), 0.0)
        p[:, [AT[i] for i in ids]] = l.scores(outputs(MODEL))
        r = [j for j in roots if j in {AT[i] for i in ids}]
        y = np.where(np.isin(np.arange(len(IDS)), r), JUDGED, 0)
        m = labels(p, HELD, y, 0.8)
        out[label] = dict(concepts=len(ids), top_level_precision=m["precision"], top_level_recall=m["recall"], top_level_average_precision=m["mean_average_precision"])
    return out


def unknown(vectors):
    """Hides one concept at a time and asks what its pictures get instead."""
    c = Counter()
    chosen = [i for i in IDS if len(FULL.sub[AT[i]]) == 1 and FACET[AT[i]] != "medium" and (JUDGED[HELD, AT[i]] > 0).sum() >= 8]
    x = outputs(MODEL)
    for hidden in chosen:
        ids = [i for i in IDS if i != hidden]
        l = Labeler(MODEL, rows, TUNE, restore(vectors[[AT[i] for i in ids]]), Tree(ids))
        at = [i for i in HELD if JUDGED[i, AT[hidden]] > 0]
        for i, p in zip(at, l.scores(x[at])):
            facet = FACET[AT[hidden]]
            said = [s for s, _ in name(p, l.tree)[0] if CONCEPTS[s]["facet"] == facet]
            c["pictures"] += 1
            if not said:
                c["nothing said"] += 1
            elif said[0] in above(hidden):
                c["a correct broader label"] += 1
            else:
                c[{1: "another confirmed label", 0: "an unjudged label", -1: "a wrong label"}[int(GUESSED[i, AT[said[0]]])]] += 1
    return dict(hidden_concepts=len(chosen), **c)


def classifier(m, mapping):
    p = outputs(m)
    p = np.exp(p - p.max(1, keepdims=True))
    p /= p.sum(1, keepdims=True)
    q, cover = np.zeros((len(p), len(IDS))), np.zeros(len(IDS), bool)
    for i, cs in mapping.items():
        for a in {a for c in cs for a in above(c)}:
            q[:, AT[a]] += p[:, i]
            cover[AT[a]] = True
    return np.where(cover, np.log(q + 1e-3) - np.log(1e-3), 0)


NAMES = [c["name"] for c in sorted(corpus.coco()["categories"], key=lambda c: c["id"])]


def detector(m, prominent=True):
    d = outputs(m)
    q = np.zeros((len(d), len(IDS)))
    side = np.sqrt(np.clip((d[:, :, 4] - d[:, :, 2]) * (d[:, :, 5] - d[:, :, 3]), 0, 1))
    for i, c in enumerate(NAMES):
        s = np.where(d[:, :, 1] == i, d[:, :, 0] * (np.minimum(1, 2 * side) if prominent else 1), 0).max(1)
        for a in {a for x in T.COCO[c] for a in above(x)}:
            q[:, AT[a]] = np.maximum(q[:, AT[a]], s)
    return 5 * q


def boxes(m, least=0.5):
    """Mean average precision at half overlap over held COCO pictures."""
    d = outputs(m)
    at = [i for i in HELD if rows[i]["group"] == "coco"]
    out = []
    for k, c in enumerate(NAMES):
        total, found = 0, []
        for i in at:
            w, h = rows[i]["size"]
            want = [o["box"] for o in rows[i]["objects"] if o["name"] == c and not o["crowd"]]
            crowd = [o["box"] for o in rows[i]["objects"] if o["name"] == c and o["crowd"]]
            total += len(want)
            free = [[x / w, y / h, (x + bw) / w, (y + bh) / h] for x, y, bw, bh in want]
            for b in sorted((b for b in d[i] if b[1] == k and b[0] > 0.05), key=lambda b: -b[0]):

                def iou(a):
                    iw, ih = min(a[2], b[4]) - max(a[0], b[2]), min(a[3], b[5]) - max(a[1], b[3])
                    inter = max(0, iw) * max(0, ih)
                    return inter / ((a[2] - a[0]) * (a[3] - a[1]) + (b[4] - b[2]) * (b[5] - b[3]) - inter + 1e-9)

                best = max(free, key=iou, default=None)
                if best is not None and iou(best) >= least:
                    free.remove(best)
                    found.append((b[0], 1))
                elif not crowd:
                    found.append((b[0], 0))
        if total >= 3:
            found.sort(key=lambda f: -f[0])
            hit = np.array([f[1] for f in found])
            rate = np.cumsum(hit) / np.arange(1, len(hit) + 1) if len(hit) else hit
            out.append(float((rate * hit).sum() / total) if len(hit) else 0.0)
    return dict(classes=len(out), map50=round(float(np.mean(out)), 3))


def tally(said, at):
    c = Counter(verdict(said(i), i, GUESSED) for i in at)
    return dict(pictures=len(at), **{k: c[k] for k in ("right", "wrong", "unjudged", "nothing")})


def cascades(base, p):
    """Two routes that use a second model for some pictures only.

    classifier first   MobileNetV4 answers when it is sure, SigLIP 2 otherwise
    specialists last   RF-DETR and Places365 join only where one label or none
                       was convincing
    """
    small = np.exp(outputs("mobilenetv4") - outputs("mobilenetv4").max(1, keepdims=True))
    small /= small.sum(1, keepdims=True)
    names = T.imagenet()
    place = [l.split()[0][3:].replace("/", "-") for l in (models.MODELS / "places-r18/categories_places365.txt").read_text().splitlines()]
    f = np.concatenate([features(unit(outputs(MODEL)) @ base.vectors.T, base.mean), detector("rfdetr-n")[:, :, None], classifier("places-r18", {i: T.PLACES.get(s, []) for i, s in enumerate(place)})[:, :, None]], -1)
    t = np.array(TUNE)
    r, c = np.nonzero(GUESSED[t])
    b = fit(f[t][r, c], (GUESSED[t][r, c] > 0).astype(float))
    q = 1 / (1 + np.exp(-(b[0] + f @ b[1:])))
    q = np.stack([q[:, k].max(1) for k in FULL.sub], 1)
    plain = {i: [s for s, _ in name(p[i])[0]] for i in HELD}
    out = {}
    for label, at in (("all held pictures", HELD), ("open images", [i for i in HELD if rows[i]["group"] == "oi"])):
        o = out[label] = {"embedding only": tally(plain.get, at)}
        for least in (0.5, 0.7, 0.9):
            sure = {i for i in at if small[i].max() >= least and names.get(int(small[i].argmax()))}
            o[f"classifier first at {least}"] = tally(lambda i: [names[int(small[i].argmax())][0]] if i in sure else plain[i], at) | dict(second_model=share(len(at) - len(sure), len(at)))
        weak = {i for i in at if len(plain[i]) < 2}
        o["specialists last"] = tally(lambda i: [s for s, _ in name(q[i])[0]] if i in weak else plain[i], at) | dict(second_model=share(len(weak), len(at)))
    return out


def specialists(base):
    """What each specialist adds to the embedding model, refitted together."""
    scenes = [l.split()[0][3:].replace("/", "-") for l in (models.MODELS / "places-r18/categories_places365.txt").read_text().splitlines()]
    extra = {"efficientnet-b0": classifier("efficientnet-b0", T.imagenet()), "mobilenetv4": classifier("mobilenetv4", T.imagenet()), "places-r18": classifier("places-r18", {i: T.PLACES.get(s, []) for i, s in enumerate(scenes)})}
    extra |= {m: detector(m) for m in models.DETECT}
    extra["rfdetr-n without size"] = detector("rfdetr-n", False)
    sim = unit(outputs(MODEL)) @ base.vectors.T
    f = features(sim, base.mean)
    out = {}
    t = np.array(TUNE)
    r, c = np.nonzero(GUESSED[t])
    for combo in [(), ("mobilenetv4",), ("efficientnet-b0",), ("places-r18",), ("dfine-n",), ("rfdetr-n",), ("rfdetr-n without size",), ("ssd-mobilenet",), ("yolox-tiny",), ("rfdetr-n", "places-r18"), ("rfdetr-n", "places-r18", "efficientnet-b0")]:
        g = np.concatenate([f] + [extra[e][:, :, None] for e in combo], -1)
        b = fit(g[t][r, c], (GUESSED[t][r, c] > 0).astype(float))
        p = 1 / (1 + np.exp(-(b[0] + g @ b[1:])))
        row = {}
        for kind, y in (("home", ("coco", "places", "imagenet")), ("open images", ("oi",))):
            at = [i for i in HELD if rows[i]["group"] in y]
            v = Counter(verdict([s for s, _ in name(p[i])[0]], i, GUESSED) for i in at)
            row[kind] = dict(right=v["right"], wrong=v["wrong"], unjudged=v["unjudged"], nothing=v["nothing"], average_precision=labels(p, at)["mean_average_precision"])
        out[" + ".join(("embedding",) + combo)] = row
    return out


def agreement(p):
    """Is a label more often right when a second model shares it?"""
    other = {}
    for m in ("siglip2-b16", "clip-b32"):
        other[m] = Labeler(m, rows, TUNE).scores(outputs(m))
    other["rfdetr-n"] = detector("rfdetr-n") / 5
    out = {}
    for m, q in other.items():
        c = Counter()
        for i in HELD:
            for s, score in name(p[i])[0]:
                if m == "rfdetr-n" and not any(s in above(x) for xs in T.COCO.values() for x in xs):
                    continue
                v = GUESSED[i, AT[s]]
                if v:
                    c["shared" if q[i, AT[s]] >= 0.5 else "alone", v > 0] += 1
        out[m] = {k: dict(judged=c[k, True] + c[k, False], right=share(c[k, True], c[k, True] + c[k, False])) for k in ("shared", "alone")}
    return out


def degraded(out, p):
    """Changed copies of held COCO pictures, against their originals."""
    at = {}
    index = {r["path"]: i for i, r in enumerate(rows)}
    for i, r in enumerate(rows):
        if r["group"] == "altered" and r["split"] == "held":
            at.setdefault(r["how"], []).append(i)
    plain = sorted({index[rows[i]["source"]] for v in at.values() for i in v})
    res = {"originals": descriptions(out, p, plain, GUESSED)}
    for how, v in sorted(at.items()):
        res[how] = descriptions(out, p, v, GUESSED)
        res[how]["same_description"] = sum(out[rows[i]["path"]].get("description") == out[rows[i]["source"]].get("description") for i in v)
    return res


def main(path):
    vectors = quantise(concept_vectors(MODEL))
    base = Labeler(MODEL, rows, TUNE, restore(vectors))
    p = base.scores(outputs(MODEL))
    out = product(path)
    report = {"pictures": {"tune": len(TUNE), "held": len(HELD)}}
    report["labels_by_model"] = {m: labels(Labeler(m, rows, TUNE).scores(outputs(m)), HELD) for m in ("siglip2-b16", "siglip2-b16:q4", "siglip2-b32", "clip-b32", "tinyclip-8m")}
    report["labels_by_model"][MODEL + " (shipped)"] = labels(p, HELD)
    report["labels_by_group"] = {g: labels(p, at) for g, at in groups(HELD).items() if g in ("coco", "oi")}
    report["calibration"] = calibration(p, HELD, GUESSED)
    report["hierarchy"] = hierarchy(p, HELD)
    report["vocabulary_size"] = sizes()
    report["unknown_concepts"] = unknown(vectors)
    report["specialists"] = specialists(base)
    report["cascades"] = cascades(base, p)
    report["agreement"] = agreement(p)
    report["detectors"] = {m: boxes(m) for m in models.DETECT}
    report["descriptions"] = {g: descriptions(out, p, at, GUESSED) for g, at in groups(HELD).items()}
    report["descriptions"]["all"] = descriptions(out, p, HELD, GUESSED)
    report["descriptions_verified_labels_only"] = descriptions(out, p, HELD, JUDGED)
    report["descriptions"]["noise and gradients"] = descriptions(out, p, [i for i, r in enumerate(rows) if r["group"] == "strange" and r["split"] == "held"], GUESSED)
    report["degraded"] = degraded(out, p)
    flips = [out[rows[i]["path"]].get("description", "") != " ".join(CONCEPTS[c]["name"] for c, _ in name(p[i])[0]) for i in HELD]
    report["description_changes_with_jpeg_decoder"] = share(sum(flips), len(flips))
    print(json.dumps(report, indent=1))


if __name__ == "__main__":
    main(sys.argv[1])
