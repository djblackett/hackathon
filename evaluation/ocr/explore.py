"""Run engines and preprocessing over part of the corpus.

    explore.py SPLIT GROUPS ENGINES [FILTERS]     comma separated; prints totals

Predictions are kept in .m3-ocr/results/explore/ and reused.
"""

import json
import os
import sys
import time
from collections import Counter, defaultdict
from concurrent.futures import ProcessPoolExecutor
from pathlib import Path

os.environ.setdefault("OMP_NUM_THREADS", "1")
sys.path.insert(0, str(Path(__file__).resolve().parent))
from engines import ENGINES, ROOT
from filters import FILTERS
from score import compare, summary

ready = {}


def one(job):
    from PIL import Image

    path, engine, how, truth = job
    out = ROOT / "results/explore" / f"{engine}+{how}" / (path.replace("/", "_") + ".json")
    if out.exists():
        r = json.loads(out.read_text())
    else:
        if engine not in ready:
            ready[engine] = ENGINES[engine]()
        im = Image.open(ROOT / path)
        im.load()
        t = time.perf_counter()
        im, back = FILTERS[how](im)
        prepared = time.perf_counter()
        found = ready[engine](im)
        end = time.perf_counter()
        for f in found:
            f["box"] = back(f["box"])
        r = dict(found=found, prepare=prepared - t, seconds=end - prepared)
        out.parent.mkdir(parents=True, exist_ok=True)
        out.write_text(json.dumps(r))
    return compare(truth, r["found"]), r["prepare"], r["seconds"]


def main(split, groups, engines, filters="none", workers=10):
    workers = int(workers)
    rows = [r for r in json.loads((ROOT / "manifest.json").read_text()) if r["split"] == split and "words" in r
            and (r["group"] in groups.split(",") or r.get("alteration") in groups.split(","))]
    jobs = [((r.get("alteration") or r["group"], e, f), (r["path"], e, f, r["words"])) for e in engines.split(",") for f in filters.split(",") for r in rows]
    total, times = defaultdict(Counter), defaultdict(list)
    with ProcessPoolExecutor(workers) as pool:
        for (key, _), (c, prepare, seconds) in zip(jobs, pool.map(one, [j for _, j in jobs], chunksize=2)):
            total[key] += c
            times[key].append((prepare, seconds))
    for key in sorted(total):
        s, t = summary(total[key]), sorted(b for _, b in times[key])
        print(f"{key[0]:12} {key[1]:17} {key[2]:11} n={s['files']:3} recall={s['word_recall']} prec={s['word_precision']} f1={s['word_f1']} cer={s['cer']} det={s['detection_recall']}/{s['detection_precision']} "
              f"med={t[len(t) // 2]:.2f}s max={t[-1]:.2f}s prep={sum(a for a, _ in times[key]) / len(t):.3f}s found={total[key]['found']}")


if __name__ == "__main__":
    main(*sys.argv[1:])
