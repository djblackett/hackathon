"""Measures the damaged copies and fragments of `relate --damaged` on files made
from real ones.

    python3 -I evaluation/relate/pieces.py dev | held | real

Halves, checks and statistics are those of cuts.py. Sources that the program
already relates to each other are left out, so that what is true about every
pair is known from how the files were made.
"""

import importlib.util
import json
import os
import random
import shutil
import subprocess
import sys
from collections import Counter
from pathlib import Path

spec = importlib.util.spec_from_file_location("cuts", Path(__file__).with_name("cuts.py"))
cuts = importlib.util.module_from_spec(spec)
spec.loader.exec_module(cuts)

SMALLEST = 80 << 10

CASES = {
    "hole": 2, "holes": 1, "overwritten": 1, "inserted": 1, "deleted": 1, "beginning-lost": 1,  # damaged, intact present
    "siblings": 1,            # intact and two damaged variants
    "fragment": 4,            # a piece of the intact file
    "embedded": 1,            # the whole file also inside a larger one
    "shared-part": 1,         # two files with a third of their bytes in common
    "no-original": 1,         # two damaged variants, the intact one absent
    "only-edited": 1,         # a damaged file, and only a later edit of the original
}
DAMAGE = ("hole", "holes", "overwritten", "inserted", "deleted", "beginning-lost")


def damaged(b, how, rng):
    size = len(b)
    at = rng.randrange(size // 10, size * 7 // 10)
    n = min(rng.choice((4096, 16384, 65536, 262144)), size // 4)
    if how == "hole":
        return b[:at] + bytes(n) + b[at + n:]
    if how == "holes":
        for _ in range(rng.randrange(2, 5)):
            a, m = rng.randrange(size // 10, size * 8 // 10), min(rng.choice((4096, 16384)), size // 16)
            b = b[:a] + bytes(m) + b[a + m:]
        return b
    if how == "overwritten":
        return b[:at] + rng.randbytes(n) + b[at + n:]
    if how == "inserted":
        return b[:at] + rng.randbytes(rng.randrange(100, 20000)) + b[at:]
    if how == "deleted":
        return b[:at] + b[at + rng.randrange(100, min(20000, size // 5)):]
    return b[size * rng.randrange(5, 30) // 100:]  # beginning-lost


def alone(all_sources):
    """Sources that the program relates to no other source."""
    folder = cuts.WORK / "pieces-sources"
    shutil.rmtree(folder, ignore_errors=True)
    folder.mkdir(parents=True)
    for h, b in all_sources.items():
        (folder / h).write_bytes(b)
    report, _ = cuts.tool(".", cwd=folder)
    name = {f["id"]: os.path.basename(f["path"]) for f in report["files"]}
    taken = set()
    for x in report["relations"]:
        taken |= {name[i] for i in [x["from"], x.get("to")] + x.get("candidates", []) if i}
    shutil.rmtree(folder)
    return {h: b for h, b in all_sources.items() if h not in taken}


def make(half, folder, kept):
    wanted = [c for c, n in CASES.items() for _ in range(n)]
    truth = {}
    mine = sorted(h for h in kept if int(h[-1], 16) % 2 == half)
    for i, h in enumerate(mine):
        b, rng = kept[h], random.Random(h)
        case = wanted[rng.randrange(len(wanted))]
        files, expected = {"l": b}, {}
        if case in DAMAGE:
            files["s"] = damaged(b, case, rng)
            expected["s"] = ("damaged-copy", "l", case)
        elif case == "siblings":
            for role, how in (("s", "hole"), ("t", "holes")):
                files[role] = damaged(b, how, rng)
                expected[role] = ("damaged-copy", "l", how)
        elif case == "fragment":
            n = rng.randrange(68 << 10, max(len(b) * 45 // 100, (68 << 10) + 1))
            at = rng.randrange(0, max(len(b) - n, 1))
            files["s"] = b[at:at + n]
            if 2 * len(files["s"]) <= len(b) and len(files["s"]) >= 64 << 10:
                expected["s"] = ("fragment", "l", case)
        elif case == "embedded":
            files = {"s": b, "l": rng.randbytes(len(b)) + b + rng.randbytes(len(b))}
        elif case == "shared-part":
            third = len(b) // 3
            files = {"s": b, "l": rng.randbytes(third) + b[third:2 * third] + rng.randbytes(third)}
        elif case == "no-original":
            files = {"s": damaged(b, "hole", rng), "t": damaged(b, "holes", rng)}
        else:  # only-edited
            later = damaged(b, "overwritten", random.Random(h + "edit"))
            files = {"s": damaged(b, "hole", rng), "l": later}
            expected["s"] = ("damaged-copy", "l", case)
        names = {}
        for role, content in files.items():
            name = f"{rng.randrange(16 ** 8):08x}-{i}{role}"
            d = folder / name[:2]
            d.mkdir(exist_ok=True)
            (d / name).write_bytes(content)
            names[role] = f"{name[:2]}/{name}"
        for role in files:
            what, to, how = expected.get(role, (None, None, None))
            truth[names[role]] = dict(case=case, role=role, what=what, to=names.get(to), how=how, kind=cuts.kind(b))
    return truth, len(mine)


def true_ranges(x, folder, path):
    if "segments" not in x:
        return True
    a, b = (folder / path[x["from"]]).read_bytes(), (folder / path[x["to"]]).read_bytes()
    return all(a[s["at"]:s["at"] + s["bytes"]] == b[s["in"]:s["in"] + s["bytes"]] for s in x["segments"])


def controlled(half):
    cuts.SMALLEST = SMALLEST
    all_sources = cuts.sources()
    kept = alone(all_sources)
    folder = cuts.WORK / f"pieces-{half}"
    shutil.rmtree(folder, ignore_errors=True)
    folder.mkdir(parents=True)
    truth, n = make(dict(dev=0, held=1)[half], folder, kept)
    report, seconds = cuts.tool(".", cwd=folder)
    path = {f["id"]: os.path.normpath(f["path"]) for f in report["files"]}
    relations = [x for x in report["relations"] if x["type"] == "shares-segments"]
    by = {path[x["from"]]: x for x in relations}
    out = dict(half=half, sources=n, sources_left_out_as_related=len(all_sources) - len(kept),
               files=len(truth), megabytes=round(sum(p.stat().st_size for p in folder.rglob("*") if p.is_file()) / 1e6),
               seconds=seconds, complete=report["complete"], incomplete=report.get("incomplete", []))
    out["cases"] = dict(sorted(Counter(t["case"] for t in truth.values() if t["role"] in "sl").items()))
    out["facts"] = dict(reported=len(relations), with_ranges=sum("segments" in x for x in relations),
                        false=sum(not true_ranges(x, folder, path) for x in relations))
    likely, wrong, possible = {}, {}, Counter()
    for name, x in by.items():
        r = x.get("reading")
        if not r or r["strength"] not in ("likely", "possible"):
            continue
        t = truth.get(name) or dict(case="not-made", what=None, to=None)
        right = t["what"] == r["what"] and x.get("to") and path[x["to"]] == t["to"]
        if r["strength"] == "possible":
            possible[t["case"]] += 1
            continue
        likely.setdefault(r["what"], Counter())[t["case"]] += 1
        if not right:
            wrong.setdefault(r["what"], Counter())[t["case"]] += 1
    out["possible_by_case"] = dict(possible)
    for what in ("damaged-copy", "fragment"):
        got, bad = likely.get(what, Counter()), wrong.get(what, Counter())
        fair, errors = sum(v for c, v in got.items() if c != "only-edited"), sum(v for c, v in bad.items() if c != "only-edited")
        edited = got["only-edited"]
        out[what] = dict(by_case=dict(got), wrong_by_case=dict(bad),
                         without_only_edited=cuts.precision(errors, fair),
                         only_edited_counted_as_wrong=cuts.precision(errors + edited, fair + edited))
    recall = {}
    for name, t in truth.items():
        if not t["what"] or t["case"] == "only-edited":
            continue
        x = by.get(name)
        how = "nothing" if not x else x["reading"]["strength"]
        # Whatever the strength, say whether it points at the intact file.
        if x and x.get("to") and path[x["to"]] != t["to"]:
            how = "another-file"
        elif x and how == "likely" and x["reading"]["what"] != t["what"]:
            how = "likely-but-wrong"
        key = t["how"]
        recall.setdefault(key, Counter())[how] += 1
    out["recall"] = {k: dict(v) for k, v in sorted(recall.items())}
    shutil.rmtree(folder)
    return out


def real():
    roots = [r for r in cuts.REAL if (cuts.ROOT / r).exists()]
    report, seconds = cuts.tool(*roots, cwd=cuts.ROOT)
    path = {f["id"]: f["path"] for f in report["files"]}
    relations = [x for x in report["relations"] if x["type"] == "shares-segments"]
    return dict(seconds=seconds, files=report["summary"]["files"], complete=report["complete"], incomplete=report.get("incomplete", []),
                relations=len(relations), false_facts=sum(not true_ranges(x, cuts.ROOT, path) for x in relations),
                readings=dict(Counter(f'{x["reading"]["what"]} {x["reading"]["strength"]}' for x in relations)))


def main(step):
    cuts.WORK.mkdir(exist_ok=True)
    subprocess.run(["go", "build", "-o", str(cuts.WORK / "recovername"), "./cmd/recovername"], cwd=cuts.ROOT, check=True)
    out = real() if step == "real" else controlled(step)
    (cuts.WORK / f"pieces-{step}.json").write_text(json.dumps(out, indent=1))
    print(json.dumps(out, indent=1))


if __name__ == "__main__":
    main(sys.argv[1])
