"""Measures `relate --pictures --crops` against known truth.

    python3 -P evaluation/relate/looks.py dev|held [program]

Build the sets with pictures.py first. Rules are set on `dev` alone. A copy
counts as found when a group or relation joins it with a file of its source.
Only counts are printed, and pairs of web pictures that need a look are written
to .m3-pictures/<set>-check.json: websites store one picture in several sizes,
so two of their files can be copies although nobody made them here.
"""

import json
import os
import subprocess
import sys
import time
from collections import Counter, defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2] / ".m3-pictures"
SAVED = "note lossless jpeg webp png gif scale thumb tone".split()


def upper(wrong, n):
    """Largest rate that would give so few errors with 5 % probability."""
    from math import comb

    lo, hi = 0.0, 1.0
    for _ in range(50):
        p = (lo + hi) / 2
        lo, hi = (p, hi) if sum(comb(n, k) * p**k * (1 - p) ** (n - k) for k in range(wrong + 1)) > 0.05 else (lo, p)
    return hi


def run(program, which, *more):
    out = ROOT / f"{which}-report.json"
    out.unlink(missing_ok=True)
    begin = time.time()
    p = subprocess.run([program, "relate", "--pictures", "--crops", "--quiet", "--workers", "12", "--report", str(out), *more, "."], cwd=ROOT / which, capture_output=True, text=True)
    if p.returncode not in (0, 3):
        sys.exit(p.stderr)
    return json.loads(out.read_text()), time.time() - begin


def pairs(r):
    """Every pair that the report states, with its reading and details."""
    path = {f["id"]: os.path.normpath(f["path"]) for f in r["files"]}
    same = defaultdict(set)  # files with equal bytes or pixels
    for g in r["copies"] + [g for g in r.get("pictures", []) if g["same"] == "pixels"]:
        for i in g["files"]:
            same[i] |= set(g["files"])
    out = []
    for g in r.get("pictures", []):
        if g["same"] == "pixels":
            out += [(path[i], path[g["files"][0]], "pixels", {}) for i in g["files"][1:]]
        else:
            out += [(path[m["file"]], path[g["files"][0]], g["reading"]["what"], m["overlap"]) for m in g["members"]]
    for x in r["relations"]:
        if x["type"] in ("looks-like", "shows-part-of"):
            for to in [x["to"]] if x.get("to") else x["candidates"]:
                what = x["reading"]["what"] if x.get("to") else "several"
                out.append((path[x["from"]], path[to], what if x["type"] == "looks-like" else "part:" + what, x["picture"]))
    return out, {path[i]: {path[j] for j in s} for i, s in same.items()}


def covers(got, want, slack=0.0):
    """Whether a box holds nearly all of another."""
    if not got or not want:
        return False
    w = max(0, min(got[2], want[2]) - max(got[0], want[0])) * max(0, min(got[3], want[3]) - max(got[1], want[1]))
    return w >= (0.8 - slack) * (want[2] - want[0]) * (want[3] - want[1])


def stages(rows, found, same, known):
    """What the plan asks of each step. A pair of unrelated or merely similar
    pictures is wrong, and is also counted once for its two series."""

    def truth(a, b):
        x, y = rows[a], rows[b]
        if x["source"] == y["source"]:
            return True
        k = "|".join(sorted((x["source"], y["source"])))
        return known.get(k) == "copy"

    def claims(pick, right=lambda a, b, o: True):
        good, bad, unknown = [], [], 0
        for a, b, what, o in found:
            if not pick(what, o):
                continue
            x, y = rows[a], rows[b]
            if x["source"] != y["source"] and x["kind"] == y["kind"] == "web" and "|".join(sorted((x["source"], y["source"]))) not in known:
                unknown += 1
            elif truth(a, b) and right(a, b, o):
                good.append(x["source"])
            else:
                bad.append(tuple(sorted((x["series"], y["series"]))))
        n, m = len(set(good)), len(set(bad))
        return dict(right=len(good), wrong=len(bad), not_checked=unknown, wrong_share=round(len(bad) / max(1, len(good) + len(bad)), 4), sources_right=n, series_wrong=m, wrong_share_by_source=round(m / max(1, n + m), 4), wrong_upper_95_by_source=round(upper(m, n + m), 4) if n + m else None)

    linked, named = defaultdict(set), defaultdict(set)
    for a, b, what, o in found:
        if truth(a, b):
            for p in (a, b):
                named[p].add(what)
                if what != "several":
                    linked[p].add(what)

    def recall(hows, least=0, kinds=None):
        """Counted by file, and by source: the mean over its files."""
        n = hit = also = 0
        by = defaultdict(list)
        for p, x in rows.items():
            if x["how"] not in hows and x["how"].partition(":")[0] not in hows or min(x.get("size", [0])) < least:
                continue
            all_ = {p} | same.get(p, set())
            ok = any(linked[q] for q in all_) or bool(same.get(p))
            n, hit, also = n + 1, hit + ok, also + (not ok and any(named[q] for q in all_))
            by[x["source"]].append(ok or any(named[q] for q in all_))
        return dict(files=n, found=hit, one_of_several=also, share=round((hit + also) / max(1, n), 4), sources=len(by), share_by_source=round(sum(sum(v) / len(v) for v in by.values()) / max(1, len(by)), 4))

    turned = lambda o: any(c.startswith(("turned", "mirrored")) for c in o.get("changes", []))
    is_ = lambda p, *k: rows[p]["how"].partition(":")[0] in k
    boxes = lambda k, key: [(rows[p].get("box"), o.get(key)) for a, b, what, o in found if o.get(key) for p in (a, b) if is_(p, k) and rows[a]["source"] == rows[b]["source"] and sum(is_(q, "edit", "crop", "border", "turn", "cut", "hole") for q in (a, b)) == 1]
    edits, crops = boxes("edit", "where"), boxes("crop", "part")
    return {
        "same-pixels": claims(lambda w, o: w == "pixels"),
        "1 saved again": dict(claims=claims(lambda w, o: w in ("saved-again", "same-page") and not turned(o)), all=recall(SAVED), from_160_pixels=recall(SAVED, 160)),
        "2 turned": dict(claims=claims(lambda w, o: w in ("saved-again", "same-page") and turned(o)), all=recall(["turn"]), from_160_pixels=recall(["turn"], 160)),
        "3 damaged": dict(claims=claims(lambda w, o: w == "damaged-picture"), **{h: recall([h]) for h in ("cut:75", "cut:50", "cut:30", "hole:60")}),
        "4 cropped": dict(claims=claims(lambda w, o: w == "part:cropped"), **{h: recall([h]) for h in ("crop:90", "crop:75", "crop:50", "crop:30", "border")}, place_right=sum(bool(g) and max(abs(x - y) for x, y in zip(g, w)) < 0.03 for w, g in crops), places=len(crops)),
        "5 one place differs": dict(claims=claims(lambda w, o: w == "one-place", lambda a, b, o: is_(a, "edit") or is_(b, "edit")), **{h: recall([h]) for h in ("edit:text", "edit:cover", "edit:paste")}, area_found=sum(covers(g, w) for w, g in edits), areas=len(edits)),
        "strong copies made by hand": recall(["strong"]),
    }


def main(which, program):
    rows = {x["path"]: x for x in json.loads((ROOT / f"{which}.json").read_text())}
    r, took = run(program, which)
    found, same = pairs(r)
    known = json.loads((ROOT / f"{which}-known.json").read_text()) if (ROOT / f"{which}-known.json").exists() else {}
    right, wrong, sources, check, bad = Counter(), Counter(), defaultdict(set), [], []
    reached = defaultdict(set)  # by file: readings that join it with its source
    for a, b, what, o in found:
        x, y = rows[a], rows[b]
        truth = x["source"] == y["source"]
        if not truth and x["kind"] == y["kind"] == "web":
            answer = known.get("|".join(sorted((x["source"], y["source"]))))
            if answer is None:
                check.append([a, b, what, x["source"], y["source"], o])
                continue
            truth = answer == "copy"
        label = what if truth else what + (" in series" if x["series"] == y["series"] else " unrelated")
        kind = x["kind"] if x["kind"] == y["kind"] else x["kind"] + "+" + y["kind"]
        (right if truth else wrong)[(label, kind)] += 1
        if truth:
            sources[what].add(x["source"])
            reached[a].add(what)
            reached[b].add(what)
        else:
            bad.append([a, b, what, kind, o])
    group = defaultdict(set)
    for a, b, what, o in found:
        if rows[a]["source"] == rows[b]["source"] and what != "several":
            group[a].add(b), group[b].add(a)
    recall = defaultdict(Counter)
    for p, x in rows.items():
        if x["how"] == "source" or x["how"] == "strong":
            continue
        kind = "drawn" if x["kind"] in ("form", "screen", "chart", "letter") else x["kind"]
        size = x.get("size", [0, 0])
        c = recall[(x["how"], kind if min(size) >= 160 or not min(size) else "small")]
        c["n"] += 1
        whats = set().union(*(reached[q] for q in {p} | same.get(p, set())))
        c["linked"] += bool(whats - {"several"}) or bool(same.get(p))
        c["named"] += bool(whats) or bool(same.get(p))
        for w in whats:
            c[w] += 1
    strong = [p for p, x in rows.items() if x["how"] == "strong"]
    print(json.dumps(dict(seconds=round(took, 1), summary=r["summary"]["pictures"], incomplete=r.get("incomplete"), scan={k: v for k, v in r["pictureScan"].items() if k != "gaps"}), indent=None))
    print("RIGHT")
    for k, v in sorted(right.items()):
        print("  ", *k, v)
    print("NOT THE SAME PICTURE")
    for k, v in sorted(wrong.items()):
        print("  ", *k, v)
    print("sources", {k: len(v) for k, v in sources.items()}, "to check", len(check))
    print("FOUND, + as one of several that fit, / of all")
    byhow = defaultdict(list)
    for (how, kind), c in recall.items():
        byhow[how].append(f"{kind} {c['linked']}" + (f"+{c['named'] - c['linked']}" if c["named"] > c["linked"] else "") + f"/{c['n']}")
    for how in sorted(byhow):
        print("  ", how, "; ".join(sorted(byhow[how])))
    print("   strong", sum(bool(reached[p]) for p in strong), "/", len(strong))
    told = stages(rows, found, same, known)
    print("STAGES")
    for k, v in told.items():
        print("  ", k)
        for q, w in v.items() if isinstance(next(iter(v.values())), dict) or any(isinstance(z, dict) for z in v.values()) else [("", v)]:
            print("      ", q, json.dumps(w))
    counts = Counter(what for *_, what, _ in found)
    (ROOT / f"{which}-result.json").write_text(json.dumps(dict(files=len(rows), sources=len({x["source"] for x in rows.values()}), series=len({x["series"] for x in rows.values()}), seconds=round(took, 1), summary=r["summary"]["pictures"], incomplete=r.get("incomplete"), stages=told, told=counts, similar_not_equal={" ".join(k): v for k, v in sorted(wrong.items())}), indent=1))
    (ROOT / f"{which}-check.json").write_text(json.dumps(check))
    (ROOT / f"{which}-bad.json").write_text(json.dumps(bad))


if __name__ == "__main__":
    main(sys.argv[1], sys.argv[2] if len(sys.argv) > 2 else str(ROOT / "bin/recovername"))
