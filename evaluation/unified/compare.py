"""Compare frozen M1 and M2 naming, a plain fallback and unified candidates.

Run from the repository root with a static probe:

    python3 -B evaluation/unified/compare.py PROBE > evaluation/results/m3.5.json

Offline. Only aggregates are printed. Human ratings apply to the exact names
that were rated, on the exact file. Any other name is counted as unverified.
Without the ignored M3a workspace only the synthetic comparison runs.
"""

import json
import os
import re
import subprocess
import sys
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path
from statistics import median

HERE = Path(__file__).resolve().parent
sys.path[:0] = [str(HERE.parent / "real"), str(HERE.parent / "names")]

from run_names import observe, score

METHODS = ("m1_recovery", "m2_rules", "fallback", "unified", "unified_recovery")
WORKERS = min(8, os.cpu_count() or 1)

# Deliberately separate from the engine's own rules. These strings describe
# software, licences, containers or links and never a document's subject.
JUNK = re.compile(
    r"^copyright|all-rights-reserved|microsoft-office|^https?(-|$)|^begin-v|^doctype|^sheet\d+$"
    r"|links-curies|python-docx|publication-information-bibl|renseignements-sur-la-publication-notice"
    r"|issn|^untitled|-x27-|zenodo$|postman-id"
)
DATED = re.compile(r"^\d{4}-\d\d-\d\d_")


def rate(n, total):
    return round(n / total, 4) if total else None


def names(o):
    """The top name of each strategy. Technical fallbacks count as silence."""
    m1 = Path(o["recovery"]).stem if o["nativeCandidates"] else ""
    m2 = o["ranked"][0]["Base"] if o["ranked"] else ""
    first = lambda key: o[key]["Pool"][0]["Base"] if o[key]["Pool"] else ""
    return dict(
        m1_recovery=m1,
        m2_rules=m2,
        fallback=m2 or m1,
        unified=first("unified"),
        unified_recovery=first("unifiedRecovery"),
    )


def pools(o):
    m2 = list(dict.fromkeys(c["Base"] for c in o["ranked"] or []))
    m1 = list(dict.fromkeys(o["nativeCandidates"] or []))
    return dict(
        m1_recovery=m1,
        m2_rules=m2,
        fallback=m2 or m1,
        unified=[p["Base"] for p in o["unified"]["Pool"] or []],
        unified_recovery=[p["Base"] for p in o["unifiedRecovery"]["Pool"] or []],
    )


def resembles(a, b):
    a, b = (set(re.findall(r"[^\W\d_]{3,}", x.casefold())) for x in (a, b))
    return bool(a and b) and len(a & b) / min(len(a), len(b)) >= 0.6


def policies(o):
    return dict(m2_rules=o["policy"], unified=o["unified"], unified_recovery=o["unifiedRecovery"])


def readable(o):
    return len((o["text"] or o["preview"] or "").strip()) > 20


def synthetic(probe):
    """Constructed files with known concepts. The test split was already spent."""
    out = {}
    for r, o in observe(probe, "all", None):
        group = out.setdefault(r["split"], {m: Counter() for m in METHODS})
        chosen, pool, policy = names(o), pools(o), policies(o)
        for m in METHODS:
            c, s = group[m], score(r, chosen[m])
            c["n"] += 1
            c["possible"] += r["possible"]
            c["good"] += s["good"]
            c["pool_has_good"] += any(score(r, b)["good"] for b in pool[m])
            c["proposed"] += bool(chosen[m])
            c["forbidden_word"] += s["bad"]
            c["proposed_when_unnameable"] += bool(chosen[m]) and not r["possible"]
            if m in policy:
                accept = policy[m]["Action"] == "accept"
                c["accepted"] += accept
                c["false_accept"] += accept and not s["good"]
                c["generic_when_unnameable"] += (
                    not r["possible"] and policy[m].get("Identity") == "generic"
                )
    return out


def corpus(rows, references):
    """No labels here. Coverage and shape are not correctness."""
    out = {}
    for m in METHODS:
        c = Counter()
        chosen = [(names(o)[m], pools(o)[m], o, ref) for (_, o), ref in zip(rows, references)]
        repeated = Counter(n for n, *_ in chosen if n)
        overlap = []
        for name, pool, o, ref in chosen:
            c["proposed"] += bool(name)
            c["silent_with_readable_text"] += not name and readable(o)
            c["technical_or_boilerplate"] += bool(JUNK.search(name))
            c["single_word"] += bool(name) and "-" not in name
            c["incidental_timestamp_prefix"] += bool(DATED.search(name))
            c["shares_name_with_another_file"] += repeated[name] > 1
            c["pool_entries"] += len(pool)
            c["pools_with_choice"] += len(pool) > 1
            if ref:
                words = set(re.findall(r"[^\W\d_]{3,}", name.casefold()))
                overlap.append(len(words & ref) / len(ref))
        n = len(chosen)
        out[m] = dict(
            c,
            distinct_names=len(repeated),
            coverage=rate(c["proposed"], n),
            screened_coverage=rate(c["proposed"] - c["technical_or_boilerplate"], n),
            reference=dict(
                files=len(overlap),
                any_word=rate(sum(x > 0 for x in overlap), len(overlap)),
                half_the_words=rate(sum(x >= 0.5 for x in overlap), len(overlap)),
            ),
        )
        if m in ("m2_rules", "unified", "unified_recovery"):
            p = [policies(o)[m] for _, o in rows]
            out[m]["actions"] = Counter(x["Action"] for x in p)
            out[m]["bands"] = Counter(x["Name"] for x in p)
            if m != "m2_rules":
                out[m]["identity"] = Counter(x["Identity"] for x in p)
    m2_accepts = {
        i: o["ranked"][0]["Base"] for i, (_, o) in enumerate(rows) if o["policy"]["Action"] == "accept"
    }
    ours = {
        i: o["unified"]["Pool"][0]["Base"]
        for i, (_, o) in enumerate(rows)
        if o["unified"]["Action"] == "accept"
    }
    out["accept_only_where_m2_accepts_the_same_name"] = all(m2_accepts.get(i) == b for i, b in ours.items())
    empty = [o for _, o in rows if not o["ranked"] and readable(o)]
    out["readable_files_with_empty_m2_pool"] = dict(
        files=len(empty),
        filled={m: sum(bool(names(o)[m]) for o in empty) for m in METHODS},
        filled_after_screen={
            m: sum(bool(names(o)[m]) and not JUNK.search(names(o)[m]) for o in empty) for m in METHODS
        },
    )
    changed = Counter()
    for _, o in rows:
        a, b = names(o)["fallback"], names(o)["unified"]
        changed["same" if a == b else "lost" if a and not b else "gained" if b and not a else "different"] += 1
        changed["lost_only_technical_text"] += bool(a and not b and JUNK.search(a))
    out["unified_against_fallback"] = changed
    return out


def pilot(rows, key, ratings):
    """Diagnostic only. These same files motivated the changes."""
    by_id = {fid: o for fid, o in rows}
    out, transitions, classes = {}, defaultdict(Counter), defaultdict(Counter)
    misses = defaultdict(lambda: defaultdict(Counter))
    for m in METHODS:
        c = Counter()
        for r, grades in zip(key, ratings):
            if grades is None:
                continue
            o = by_id[r["id"]]
            name = names(o)[m]
            old = r["names"]["rules"]
            grade = grades.get(name)
            label = (
                "silent" if not name else "unverified" if grade is None
                else "informative" if grade == 4 else "generic" if grade == 3 else "rejected"
            )
            c[label] += 1
            if label == "unverified":
                # A similarity, never a rating.
                c["unverified_but_resembles_a_name_rated_informative"] += any(
                    g == 4 and resembles(name, rated) for rated, g in grades.items()
                )
            before = grades.get(old)
            transitions[m][f"{'silent' if not old else before}->{label}"] += 1
            if not old and any(g >= 3 for g in grades.values()):
                misses[r["format"]][m][label] += 1
        n = sum(g is not None for g in ratings)
        useful = c["informative"] + c["generic"]
        out[m] = dict(
            c, rated_files=n, verified_useful=useful, verified_useful_coverage=rate(useful, n),
            verified_informative_coverage=rate(c["informative"], n),
            proposed_coverage=rate(n - c["silent"], n),
            pool_contains_verified_informative=sum(
                any(g.get(b) == 4 for b in pools(by_id[r["id"]])[m])
                for r, g in zip(key, ratings) if g is not None
            ),
        )
    for r, grades in zip(key, ratings):
        for p in by_id[r["id"]]["unified"]["Pool"] or []:
            if grades and p["Base"] in grades:
                classes[str(grades[p["Base"]])][p["Class"]] += 1
    return dict(
        methods=out,
        five_missing_pools={f: dict(v) for f, v in misses.items()},
        m2_grade_to_new_status=transitions,
        engine_class_by_human_grade=classes,
    )


def damaged(rows):
    """Paired mutations. Never add these to the count of originals."""
    out = defaultdict(lambda: defaultdict(Counter))
    for kind, o in rows:
        for m in METHODS:
            c, name = out[kind][m], names(o)[m]
            c["n"] += 1
            c["proposed"] += bool(name)
            c["technical_or_boilerplate"] += bool(JUNK.search(name))
            c["used_planted_title"] += kind == "stale" and name.startswith("draft-minutes")
            if m in policies(o):
                c["accepted"] += policies(o)[m]["Action"] == "accept"
    return out


def real(probe):
    from corpus import ROOT, verify
    from isolate import run
    from observe import variants
    from analyse import reference

    load = lambda name: json.loads((ROOT / (name + ".json")).read_text())
    manifest = load("manifest")["files"]
    binary = probe.read_bytes()

    def one(job):
        fid, kind, suffix, data = job
        return fid, kind, json.loads(run(binary, data, suffix, ["in/000000" + suffix]))

    jobs = [
        (r["id"], kind, suffix, data)
        for r in manifest
        for kind, suffix, data in variants(r, verify(ROOT / r["id"], r["id"]))
        if kind != "nominal"
    ]
    with ThreadPoolExecutor(WORKERS) as pool:
        results = list(pool.map(one, jobs))
    main = [(fid, o) for fid, kind, o in results if kind == "missing"]
    stored = {
        x["id"]: next(c for c in x["cases"] if c["kind"] == "missing")["names"]
        for x in load("observations")["rows"]
    }
    for fid, o in main:
        now = names(o)
        if (now["m1_recovery"], now["m2_rules"]) != (stored[fid]["native"], stored[fid]["rules"]):
            raise ValueError("a frozen baseline changed")
    out = dict(
        originals=len(main),
        frozen_baselines_reproduced=len(main),
        automated=corpus(main, [reference(r) for r in manifest]),
        mutations=damaged([(kind, o) for _, kind, o in results if kind != "missing"]),
        cost=dict(
            note="measured under parallel load; use the Go benchmarks for comparison",
            m2_us_median=round(median((o["generate_ns"] + o["rank_ns"]) / 1000 for _, o in main), 1),
            unified_us_median=round(median(o["unify_ns"] / 1000 for _, o in main), 1),
            unified_us_max=round(max(o["unify_ns"] / 1000 for _, o in main), 1),
        ),
    )
    queue, key = load("queue"), load("key")
    folder = ROOT / queue["version"]
    sessions = list(folder.glob("*.export.json")) or list(folder.glob("*.json"))
    if len(sessions) != 1 or key["version"] != queue["version"]:
        out["pilot"] = "unavailable: expected one matching review session"
        return out
    answers = json.loads(sessions[0].read_text())["answers"]
    ratings = []
    for item in queue["items"][:30]:
        a = answers.get(item["token"], {})
        done = a.get("done") and a.get("decision") == "rated"
        ratings.append(
            {n: g for n, g in zip(item["options"], a["grades"], strict=True) if g != 5} if done else None
        )
    out["pilot"] = dict(
        status="diagnostic: one reviewer, provisional, and the source of these changes",
        **pilot(main, key["rows"][:30], ratings),
    )
    return out


def main():
    probe = Path(sys.argv[1]).resolve()
    report = dict(version="m3.5-1", methods=METHODS, synthetic=synthetic(probe))
    try:
        report["real"] = real(probe)
    except FileNotFoundError:
        report["real"] = "unavailable: the ignored M3a workspace is not present"
    print(json.dumps(report, indent=1, sort_keys=True))


if __name__ == "__main__":
    main()
