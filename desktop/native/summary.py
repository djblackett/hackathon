"""Prints the results of the measurement build: p50/p95/max in ms, memory in MB.

python3 summary.py result.json..."""
import json
import sys


def q(v, p):
    v = sorted(v)
    return v[min(len(v) - 1, int(p * len(v)))]


for f in sys.argv[1:]:
    d = json.load(open(f))
    print("==", f.split("/")[-1], d.get("failed", ""), d.get("step", "") if "failed" in d else "")
    if "calls" in d:
        print("  ready after %.0f, empty call p50 %.1f p95 %.1f" % (d["ready"], q(d["calls"], 0.5), q(d["calls"], 0.95)))
    for r in d.get("reviews", []):
        print("  open", {k: round(v) for k, v in r.pop("open").items()})
        for name, runs in r.items():
            stages = ("%s %.1f/%.1f/%.1f" % (k, q([t[k] for t in runs], 0.5), q([t[k] for t in runs], 0.95), max(t[k] for t in runs)) for k in runs[0])
            print("  %-9s n=%d" % (name, len(runs)), *stages)
    for m in d.get("memories", []):
        total = lambda k: sum(p.get(k, 0) for p in m["processes"])
        sums = ("%s %.0f" % (k, total(k)) for k in ("private", "working", "privateWorking", "pss", "rss") if total(k))
        print("  %-18s Go heap %.0f, program private %.0f | all %d processes:" % (m["phase"], m["heapInUse"], m["processes"][0].get("private", 0), len(m["processes"])), *sums)
