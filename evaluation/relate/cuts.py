"""Measures `relate --damaged` on cuts and look-alikes made from real files.

    python3 -I evaluation/relate/cuts.py dev      # used while building
    python3 -I evaluation/relate/cuts.py held     # reported
    python3 -I evaluation/relate/cuts.py real     # the untouched recordings

Every source file goes to one half by its checksum, and everything made from it
stays there. What is true is known from how each file was made. Only counts are
written, never names or contents.
"""

import hashlib
import json
import math
import os
import random
import shutil
import subprocess
import sys
import time
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-relate"
REAL = [".m3", ".m3-fusion/files", ".m3-images", ".m3-ocr/files", ".m3-vlm/files", "testdata", "files/input"]
SMALLEST, LARGEST = 8192, 4 << 20
MINCUT = 4096

# What is made from one source. The number is its share of the sources.
CASES = {
    "cut10": 2, "cut50": 2, "cut90": 2, "cut-padded": 2, "tail-zeroed": 1,  # really cut off, counterpart present
    "appended": 2,            # complete file, then the same with more after it
    "no-counterpart": 1,      # cut off, but the intact file is not there
    "same-beginning": 1,      # cut off, and only a file that parts from it earlier
    "two-continuations": 1,   # cut off, and two files continue it
    "only-edited": 1,         # cut off, and only a later edit of the intact file is there
}
POSITIVE = ("cut10", "cut50", "cut90", "cut-padded", "tail-zeroed")


def sha(b):
    return hashlib.sha256(b).hexdigest()


def real_files():
    for root in REAL:
        for d, _, names in os.walk(ROOT / root):
            for name in names:
                p = Path(d) / name
                if p.is_file() and not p.is_symlink():
                    yield p


def sources():
    """Different real files, none of which is the beginning of another."""
    found = {}
    for p in sorted(real_files()):
        if SMALLEST <= p.stat().st_size <= LARGEST:
            b = p.read_bytes()
            found.setdefault(sha(b), b)
    ordered = sorted(found.values())
    related = set()
    for i, a in enumerate(ordered[:-1]):
        if ordered[i + 1].startswith(a):
            related |= {sha(a), sha(ordered[i + 1])}
    return {h: b for h, b in found.items() if h not in related}


def kind(b):
    for magic, name in ((b"\xff\xd8\xff", "jpeg"), (b"\x89PNG", "png"), (b"GIF8", "gif"), (b"%PDF-", "pdf"), (b"PK\x03\x04", "zip"), (b"RIFF", "riff")):
        if b.startswith(magic):
            return name
    return "mp4" if b[4:8] == b"ftyp" else "other"


def filled(b):
    return len(b.rstrip(b"\0"))


def make(half, folder):
    """Writes the collection of one half and returns what is true about it."""
    wanted = [c for c, n in CASES.items() for _ in range(n)]
    truth = {}
    all_sources = sources()
    mine = sorted(h for h in all_sources if int(h[-1], 16) % 2 == half)
    for i, h in enumerate(mine):
        b, rng = all_sources[h], random.Random(h)
        case = wanted[rng.randrange(len(wanted))]
        cut = b[:len(b) * {"cut10": 10, "cut50": 50, "cut90": 90}.get(case, rng.randrange(30, 90)) // 100]
        files, counterpart = {}, None
        if case in ("cut10", "cut50", "cut90"):
            files, counterpart = {"s": cut, "l": b}, "l"
        elif case == "cut-padded":
            files, counterpart = {"s": cut + bytes(4096 - len(cut) % 4096), "l": b}, "l"
        elif case == "tail-zeroed":
            files, counterpart = {"s": cut + bytes(len(b) - len(cut)), "l": b}, "l"
        elif case == "appended":
            more = rng.randbytes(rng.randrange(500, 20000))
            if kind(b) == "pdf":
                more = b"\n" + more.hex().encode() + b"\nstartxref\n1\n%%EOF\n"
            files = {"s": b, "l": b + more}
        elif case == "no-counterpart":
            files = {"s": cut}
        elif case == "same-beginning":
            files = {"s": cut, "l": cut[:len(cut) // 2] + rng.randbytes(len(b))}
        elif case == "two-continuations":
            files = {"s": cut, "l": b, "m": cut + rng.randbytes(len(b) - len(cut) + 100)}
        elif case == "only-edited":
            files, counterpart = {"s": cut, "l": cut + rng.randbytes(len(b) - len(cut) + 100)}, "l"
        names = {}
        for role, content in files.items():
            name = f"{rng.randrange(16 ** 8):08x}-{i}{role}"
            d = folder / name[:2]
            d.mkdir(exist_ok=True)
            (d / name).write_bytes(content)
            names[role] = f"{name[:2]}/{name}"
        truth[names["s"]] = dict(case=case, kind=kind(b), counterpart=names.get(counterpart), eligible=filled(files["s"]) >= MINCUT)
    return truth, len(mine)


def upper(errors, n, confidence=0.95):
    """One-sided Clopper-Pearson upper bound of an error rate."""
    if not n:
        return None
    lo, hi = errors / n, 1.0
    for _ in range(60):
        p = (lo + hi) / 2
        logs = [math.lgamma(n + 1) - math.lgamma(k + 1) - math.lgamma(n - k + 1) + k * math.log(p) + (n - k) * math.log1p(-p) for k in range(errors + 1)] if 0 < p < 1 else [-math.inf]
        below = sum(math.exp(x) for x in logs)
        lo, hi = (p, hi) if below > 1 - confidence else (lo, p)
    return round(hi, 5)


def precision(errors, n):
    bound = upper(errors, n)
    return dict(reported=n, wrong=errors, observed_error=round(errors / n, 5) if n else None, upper95=bound,
                meets_target_observed=bool(n >= 300 and errors / n <= 0.01),
                establishes_below_1_percent=bool(n >= 300 and bound <= 0.01))


def tool(*args, cwd):
    begin = time.time()
    p = subprocess.run([str(WORK / "recovername"), "relate", "--quiet", "--json", "--damaged", "--workers", "8", *args], cwd=cwd, capture_output=True, text=True)
    if p.returncode not in (0, 3):
        raise SystemExit(p.stderr[-500:])
    return json.loads(p.stdout), round(time.time() - begin, 1)


def true_bytes(x, folder, path):
    """Checks a stated fact on the files themselves."""
    s = (folder / path[x["from"]]).read_bytes()
    ok = True
    for to in [x["to"]] if x.get("to") else x.get("candidates", []):
        longer = (folder / path[to]).read_bytes()
        if x["type"] == "prefix-of":
            ok &= len(longer) > len(s) and longer.startswith(s)
        else:
            ok &= len(longer) > filled(s) and longer.startswith(s.rstrip(b"\0"))
    return ok


def reference(contents):
    """Which files are the beginning of another, found by sorting and not by the program."""
    ordered = sorted(set(contents.values()))
    begins = set()
    for i, a in enumerate(ordered):
        for stripped in {a, a.rstrip(b"\0")}:
            if filled(stripped) < MINCUT:
                continue
            from bisect import bisect_right
            j = bisect_right(ordered, stripped)
            while j < len(ordered) and ordered[j] == a:
                j += 1
            if j < len(ordered) and ordered[j].startswith(stripped):
                begins.add(sha(a))
    return begins


def controlled(half):
    folder = WORK / f"cuts-{half}"
    shutil.rmtree(folder, ignore_errors=True)
    folder.mkdir(parents=True)
    truth, n = make(dict(dev=0, held=1)[half], folder)
    report, seconds = tool(".", cwd=folder)
    path = {f["id"]: os.path.normpath(f["path"]) for f in report["files"]}
    relations = [x for x in report["relations"] if x["type"] in ("prefix-of", "padded-prefix-of")]
    by = {path[x["from"]]: x for x in relations}

    out = dict(half=half, sources=n, files=sum(1 for p in folder.rglob("*") if p.is_file()),
               megabytes=round(sum(p.stat().st_size for p in folder.rglob("*") if p.is_file()) / 1e6), seconds=seconds, complete=report["complete"])
    out["cases"] = dict(sorted(Counter(t["case"] for t in truth.values()).items()))
    # Facts.
    out["facts"] = dict(reported=len(relations), false=sum(not true_bytes(x, folder, path) for x in relations))
    contents = {str(p.relative_to(folder)): p.read_bytes() for p in folder.rglob("*") if p.is_file()}
    expected = reference(contents)
    got = {sha(contents[path[x["from"]]]) for x in relations}
    out["facts"].update(expected=len(expected), missed=len(expected - got), unexpected=len(got - expected))
    # Readings.
    likely = Counter()
    wrong = Counter()
    possible = Counter()
    for name, x in by.items():
        r = x.get("reading")
        if not r or r["strength"] not in ("likely", "possible"):
            continue
        t = truth.get(name)
        right = bool(t and x.get("to") and t["counterpart"] == path[x["to"]] and t["case"] in POSITIVE + ("only-edited",))
        case = t["case"] if t else "not-a-made-file"
        if r["strength"] == "possible":
            possible["right" if right and case in POSITIVE else "wrong"] += 1
            continue
        likely[case] += 1
        if not right:
            wrong[case] += 1
    fair = [c for c in likely if c != "only-edited"]
    out["likely"] = dict(by_case=dict(likely), wrong_by_case=dict(wrong))
    out["likely"]["without_only_edited"] = precision(sum(wrong[c] for c in fair), sum(likely[c] for c in fair))
    edited = likely["only-edited"]
    out["likely"]["only_edited_counted_as_wrong"] = precision(sum(wrong.values()) - wrong["only-edited"] + edited, sum(likely.values()))
    out["possible"] = dict(possible)
    two = [by.get(name) for name, t in truth.items() if t["case"] == "two-continuations" and t["eligible"]]
    out["two_continuations"] = dict(total=len(two), **Counter((x or {}).get("reading", {}).get("strength", "fact only" if x else "nothing") for x in two))
    recall = {}
    for name, t in truth.items():
        if t["case"] not in POSITIVE or not t["eligible"]:
            continue
        x = by.get(name)
        how = "nothing" if not x else (x.get("reading") or {}).get("strength", "fact only")
        recall.setdefault(t["kind"], Counter())[how] += 1
    out["cut_files_by_format"] = {k: dict(v) for k, v in sorted(recall.items())}
    out["cut_files_too_short"] = sum(t["case"] in POSITIVE and not t["eligible"] for t in truth.values())
    shutil.rmtree(folder)
    return out


def real():
    """The recordings as they are. Facts can be checked; readings cannot."""
    roots = [r for r in REAL if (ROOT / r).exists()]
    report, seconds = tool(*roots, cwd=ROOT)
    path = {f["id"]: f["path"] for f in report["files"]}
    relations = [x for x in report["relations"] if x["type"] in ("prefix-of", "padded-prefix-of")]
    return dict(seconds=seconds, files=report["summary"]["files"], complete=report["complete"], incomplete=report.get("incomplete", []),
                facts=dict(Counter(x["type"] for x in relations)), false_facts=sum(not true_bytes(x, ROOT, path) for x in relations),
                readings=dict(Counter(x["reading"]["strength"] for x in relations if x.get("reading"))))


def main(step):
    WORK.mkdir(exist_ok=True)
    subprocess.run(["go", "build", "-o", str(WORK / "recovername"), "./cmd/recovername"], cwd=ROOT, check=True)
    out = real() if step == "real" else controlled(step)
    (WORK / f"cuts-{step}.json").write_text(json.dumps(out, indent=1))
    print(json.dumps(out, indent=1))


if __name__ == "__main__":
    main(sys.argv[1])
