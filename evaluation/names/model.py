"""Candidate-level ridge logistic comparator. No calibration/test labels in fit."""

import math


def fit(records, score):
    examples = []
    for r, o in records:
        if r["split"] != "dev":
            continue
        seen = set()
        for c in o["ranked"] or []:
            if c["Base"] in seen:
                continue
            seen.add(c["Base"])
            features = dict(c["Features"], bias=1)
            examples.append((features, score(r, c["Base"])["good"]))
    if not examples:
        raise ValueError("missing development candidates")
    weights = {k: 0 for x, y in examples for k in x}
    for step in range(350):
        gradient = {k: -0.025 * v for k, v in weights.items()}
        for x, y in examples:
            error = y - predict(weights, x)
            for k, v in x.items():
                gradient[k] += error * v / len(examples)
        for k, g in gradient.items():
            weights[k] += 0.8 * g
    return weights


def predict(weights, x):
    z = sum(weights.get(k, 0) * v for k, v in x.items())
    return 1 / (1 + math.exp(-z))


def compare(records, weights, score):
    for r, o in records:
        pool = o["ranked"] or []
        variants = {
            "rules": pool,
            "logit": sorted(
                pool,
                key=lambda c: predict(weights, dict(c["Features"], bias=1)),
                reverse=True,
            ),
        }
        for key in ("structure", "recurrence", "conflict", "noise", "field", "layout"):
            variants["drop_" + key] = sorted(
                o["raw"] or [],
                key=lambda c: c["Score"]
                - o["weights"][key] * c["Features"].get(key, 0),
                reverse=True,
            )
        for method, ordered in variants.items():
            best = ordered[0] if ordered else {}
            row = score(r, best.get("Base", ""))
            selected = score(r, best.get("Phrase", ""))
            row.update(
                id=r["id"],
                category=r["category"],
                format=r["format"],
                possible=r["possible"],
                accept=False,
                abstain=not pool,
                more=True,
                llm=None,
                false_confidence=False,
                extracted=o["extracted"],
                subject=selected["coverage"] >= 0.5,
                selected=selected["good"],
                ceiling=any(score(r, c["Base"])["good"] for c in pool),
            )
            yield method, row
