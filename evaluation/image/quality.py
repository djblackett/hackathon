"""Score formats, recovery, categories, routing and near duplicates.

    python3 evaluation/image/quality.py RECOVERNAME > evaluation/results/m4a-quality.json

Runs the shipped command with its worker processes. Only totals are printed.
Categories are scored where the truth is known without looking at a picture:
generated files, and files whose stored exposure settings show a camera.
"""

import json
import subprocess
import sys
import time
from collections import Counter, defaultdict
from itertools import combinations
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1] / ".m3-images"
UNRELATED = {"mirrored", "rotated"}  # not expected to match


def bits(a, b):
    return (int(a, 16) ^ int(b, 16)).bit_count()


def near(a, b, p=8, d=10):
    x, y = a["width"] * b["height"], b["width"] * a["height"]
    return (
        20 * abs(x - y) <= max(x, y) and bits(a["phash"], b["phash"]) <= p and bits(a["dhash"], b["dhash"]) <= d
    )


def main():
    manifest = json.loads((ROOT / "manifest.json").read_text())
    start = time.perf_counter()
    done = subprocess.run(
        [sys.argv[1], "images", "--json", "--workers", "8", str(ROOT / "files")], capture_output=True, check=True
    )
    elapsed = time.perf_counter() - start
    report = json.loads(done.stdout)
    by_path = {str(Path(e["path"]).relative_to(ROOT)): e for e in report["files"]}
    rows = [(m, by_path[m["path"]]) for m in manifest]
    status = lambda e: e["analysis"]["status"]
    pixels = lambda e: (e["analysis"].get("observed") or {}).get("pixels")
    label = lambda e: next((i["label"] for i in e["analysis"].get("inferred") or [] if i["kind"] == "category"), "none")

    damage, rowshare = defaultdict(Counter), defaultdict(list)
    for m, e in rows:
        if m["kind"] == "damaged":
            damage[m["format"] + " " + m["damage"]][status(e)] += 1
            p = pixels(e)
            if status(e) == "partial" and p.get("recoveredRows"):
                rowshare[m["format"] + " " + m["damage"]].append(p["recoveredRows"] / e["analysis"]["observed"]["height"])
    truth = defaultdict(Counter)
    for m, e in rows:
        camera = m["kind"] == "web" and (e["analysis"].get("observed") or {}).get("exposure")
        if m["origin"] == "generated" and "label" in m:
            truth[m["label"]][label(e)] += 1
        elif camera:
            # Judge the pixels alone, without the camera data that supplied the truth.
            p = pixels(e)
            seen = p["flatShare"] < 0.06 and p["colourCells"] >= 150 and p["lightShare"] < 0.7
            truth["camera photo, pixels only"]["photographic" if seen else "none"] += 1
    natural = [(m, e) for m, e in rows if m["kind"] == "web"]

    families = defaultdict(dict)
    for m, e in rows:
        if m["kind"] == "variant":
            families[m["family"]][m["variant"]] = pixels(e)
    recall = defaultdict(Counter)
    for f in families.values():
        for v, p in f.items():
            if v != "original":
                recall[v]["matched" if p.get("phash") and near(f["original"], p) else "missed"] += 1
    sweep = {}
    # Independent files with distinct bytes. Some may really show the same thing.
    distinct = {e["sha256"]: pixels(e) for m, e in natural if status(e) == "decoded" and pixels(e).get("phash")}
    pairs = list(combinations(distinct.values(), 2))
    for p, d in ((4, 6), (6, 8), (8, 10), (10, 12), (12, 16)):
        good = [near(f["original"], q, p, d) for f in families.values() for v, q in f.items() if v not in UNRELATED | {"original"}]
        sweep[f"phash<={p} dhash<={d}"] = dict(
            recall=round(sum(good) / len(good), 4), matching_independent_pairs=sum(near(a, b, p, d) for a, b in pairs)
        )

    m3a = [e for m, e in natural if "m3a-" in m["path"]]
    out = dict(
        version=report["version"],
        files=len(rows), kinds=Counter(m["kind"] for m, _ in rows), origins=Counter(m["origin"] for m, _ in rows),
        scan_seconds_8_workers=round(elapsed, 1),
        independent=dict(
            status=Counter(f'{e["analysis"]["format"]} {status(e)}' for _, e in natural),
            truncated_upstream=sum(not m["intact"] for m, _ in natural),
            truncated_upstream_partly_recovered=sum(not m["intact"] and status(e) == "partial" for m, e in natural),
            category_unverified=Counter(label(e) for _, e in natural), next=Counter(e["analysis"]["next"] for _, e in natural),
            stored_text_fields=Counter(f["source"] for _, e in natural for f in e["analysis"].get("embedded") or []),
        ),
        m3a_webp=dict(files=len(m3a), status=Counter(map(status, m3a)), category_unverified=Counter(map(label, m3a)),
                      with_stored_text=sum(bool(e["analysis"].get("embedded")) for e in m3a), next=Counter(e["analysis"]["next"] for e in m3a)),
        damaged=damage, recovered_rows_median={k: round(sorted(v)[len(v) // 2], 3) for k, v in rowshare.items()},
        hostile={Path(m["path"]).name: dict(expected=m["expect"], got=status(e)) for m, e in rows if m["kind"] == "hostile"},
        category_by_known_truth=truth,
        route_by_kind={k: Counter(e["analysis"]["next"] for m, e in rows if m["kind"] == k) for k in ("screenshot", "scan", "page", "icon")},
        near_duplicates=dict(families=len(families), at_shipped_limits=recall, independent_files=len(distinct), independent_pairs=len(pairs), limits=sweep),
    )
    print(json.dumps(out, indent=1, sort_keys=True))


if __name__ == "__main__":
    main()
