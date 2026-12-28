"""From an image vector to labels. internal/vision/decide.go is the product's
copy of this file, and test_parity in run.py checks that both agree.

A vector is compared with one vector per concept. Three numbers matter:

    near    similarity of the best match in the concept's subtree
    lift    how far that is above what an average picture scores
    margin  how far it is above the best unrelated concept of the same facet

A logistic function of the three, fitted on the tuning split, gives a score. A
broader concept never scores below a narrower one, so labels are consistent.
"""

import json
import sys
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
from truth import CONCEPTS, VOCABULARY, above, presumed, truth
from zeroshot import outputs, text, unit

IDS = list(CONCEPTS)
AT = {c: i for i, c in enumerate(IDS)}


class Tree:
    """The parts of the vocabulary that scoring needs. Subsets are allowed."""

    def __init__(self, ids=IDS):
        self.ids = ids
        keep = set(ids)
        self.up = [[a for a in above(i) if a in keep] for i in ids]
        self.facet = np.array([CONCEPTS[i]["facet"] for i in ids])
        n = len(ids)
        self.sub = [np.array([k for k in range(n) if i in self.up[k]]) for i in ids]
        self.rival = [np.array([k for k in range(n) if self.facet[k] == self.facet[j] and ids[k] not in self.up[j] and ids[j] not in self.up[k]], int) for j in range(n)]


FULL = Tree()


def concept_vectors(model, ids=IDS, templates=None):
    templates = templates or VOCABULARY["templates"]
    text(model, [t.format(s) for i in ids for s in CONCEPTS[i]["say"] for t in templates])
    return unit(np.stack([text(model, [t.format(s) for s in CONCEPTS[i]["say"] for t in templates]).mean(0) for i in ids]))


def features(sim, mean, tree=FULL):
    lift = sim - mean
    near = np.stack([sim[:, k].max(1) for k in tree.sub], 1)
    high = np.stack([lift[:, k].max(1) for k in tree.sub], 1)
    margin = np.stack([near[:, j] - (sim[:, k].max(1) if len(k) else 0) for j, k in enumerate(tree.rival)], 1)
    return 100 * np.stack([near, high, margin], -1)


def fit(x, y, ridge=1e-3):
    x = np.c_[np.ones(len(x)), x]
    b = np.zeros(x.shape[1])
    for _ in range(40):
        p = 1 / (1 + np.exp(-x @ b))
        g = x.T @ (p - y) / len(y) + ridge * np.r_[0, b[1:]]
        h = (x * (p * (1 - p))[:, None]).T @ x / len(y) + ridge * np.diag(np.r_[0, np.ones(len(b) - 1)])
        b -= np.linalg.solve(h, g)
    return b


def known(rows, guess=False):
    """1 confirmed, -1 ruled out, 0 unknown, per picture and concept."""
    y = np.zeros((len(rows), len(IDS)), int)
    for k, r in enumerate(rows):
        yes, no = truth(r)
        if guess:
            no = no | presumed(r)
        y[k, [AT[c] for c in yes]] = 1
        y[k, [AT[c] for c in no]] = -1
    return y


class Labeler:
    def __init__(self, model, rows, at, vectors=None, tree=FULL):
        """Calibrates on the pictures `at`, which must be tuning pictures."""
        assert all(rows[i]["split"] == "tune" for i in at)
        self.tree, self.model = tree, model
        self.vectors = concept_vectors(model, tree.ids) if vectors is None else vectors
        sim = unit(outputs(model)[at]) @ self.vectors.T
        self.mean = sim.mean(0)
        y = known([rows[i] for i in at], True)[:, [AT[i] for i in tree.ids]]
        r, c = np.nonzero(y)
        self.weights = fit(features(sim, self.mean, tree)[r, c], (y[r, c] > 0).astype(float))

    def scores(self, x):
        f = features(unit(x) @ self.vectors.T, self.mean, self.tree)
        p = 1 / (1 + np.exp(-(self.weights[0] + f @ self.weights[1:])))
        return np.stack([p[:, k].max(1) for k in self.tree.sub], 1)  # lift has a negative weight

    def labels(self, p, least=0.7):
        """The narrowest accepted concepts of one picture, best first."""
        yes = p >= least
        out = [j for j in np.nonzero(yes)[0] if yes[self.tree.sub[j]].sum() == 1]
        return [(self.tree.ids[j], float(p[j])) for j in sorted(out, key=lambda j: -p[j])]


# Mediums whose content is worth describing. A chart has no scene.
DEPICTS = {"photo", "plain", "artwork", "painting", "drawing", "illustration", "poster", "advertisement", "book-cover"}
UNSPOKEN = {"photo", "plain", "pattern", "object", "household", "event"}
DOUBT = 0.2  # content is kept unless another medium leads by more than this
BROAD = {"nature", "urban", "indoor", "garden"}  # said only when nothing else is


def pick(p, tree, facet, least):
    """The best leaf of a facet, or its narrowest accepted ancestor."""
    leaf = [j for j in range(len(tree.ids)) if tree.facet[j] == facet and len(tree.sub[j]) == 1]
    if not leaf:
        return None
    j = max(leaf, key=lambda j: p[j])
    at = {i: k for k, i in enumerate(tree.ids)}
    for a in [tree.ids[j]] + [a for a in tree.up[j] if a != tree.ids[j]]:
        if p[at[a]] >= least:
            return a, float(p[at[a]])
    return None


def repeats(subject, scene):
    """A swimming pool already implies swimming, and a bedroom a bed."""
    return all(any(w.startswith(s) for w in scene.split()) for s in subject.split())


def name(p, tree=FULL, least=0.8):
    """Parts of a name, and how much they say: descriptive, generic or none."""
    leaf = [j for j in range(len(tree.ids)) if tree.facet[j] == "medium"]
    shows = max((p[j] for j in leaf if tree.ids[j] in DEPICTS), default=0) >= max(p[j] for j in leaf) - DOUBT
    medium = pick(p, tree, "medium", least)
    parts = []
    if shows:
        parts = [x for x in (pick(p, tree, f, least) for f in ("subject", "scene")) if x]
    if len(parts) == 2 and repeats(CONCEPTS[parts[0][0]]["name"], CONCEPTS[parts[1][0]]["name"]):
        parts = parts[1:]
    if medium:
        parts.append(medium)
    said = [x for x in parts if x[0] not in UNSPOKEN]
    said = [x for x in said if x[0] not in BROAD] or said
    return said, "descriptive" if len(said) > 1 else "generic" if said else "none"


def tuning(rows):
    return [i for i, r in enumerate(rows) if r["split"] == "tune" and r["group"] not in ("altered", "strange")]


if __name__ == "__main__":
    from models import manifest

    rows = manifest()
    for m in sys.argv[1:] or ["siglip2-b16"]:
        l = Labeler(m, rows, tuning(rows))
        print(m, "weights", l.weights.round(3))
        x = outputs(m)
        p = l.scores(x)
        for least in (0.5, 0.6, 0.7, 0.8, 0.9):
            line = []
            for g in ("coco", "oi", "places", "imagenet", "rvl", "web", "app", "diagram", "chart", "strange"):
                right = wrong = unknown = some = 0
                at = [i for i, r in enumerate(rows) if r["group"] == g and r["split"] == "tune"]
                for i in at:
                    yes, no = truth(rows[i])
                    got = l.labels(p[i], least)
                    some += bool(got)
                    for c, _ in got:
                        right, wrong, unknown = right + (c in yes), wrong + (c in no), unknown + (c not in yes and c not in no)
                line.append(f"{g} {some}/{len(at)} {right}/{wrong}/{unknown}")
            print(least, " | ".join(line))
