"""Offline M3b. The only output is an aggregate inside the private working directory."""

import argparse
import json
from collections import Counter, defaultdict
from itertools import combinations
from pathlib import Path

from analyse import METHODS, rate, reference, words
from corpus import ROOT, HERE, save, sha, verify
from isolate import run
from observe import WEIGHTS, predict
from sample import packet, sample, split
from serve import validate

# The same tokens and quality predicate used by the synthetic M2 harness.
from run_names import score, tokens


def load(name):
    return json.loads((ROOT / (name + ".json")).read_text())


def check(ok, why):
    if not ok:
        raise ValueError(why)


def audit(queue, key, observed, manifest, probe):
    """Rebuild the queue from frozen observations and replay all pilot proposals."""
    n = 30
    entries = observed["rows"]
    check(
        observed["freeze"] == json.loads((HERE.parent / "results/m3a.json").read_text())["freeze"],
        "different freeze",
    )
    check(manifest["version"] == "m3a-1" and len(entries) == 250, "different corpus")
    check(sha((ROOT / "probe").read_bytes()) == observed["tools"]["probe"], "snapshot tool changed")
    check(
        all(set(i) == {"token", "options", "text", "image", "hashes"} for i in queue["items"]),
        "blind fields",
    )
    check(
        queue["version"]
        == key["version"]
        == sha(json.dumps([observed["recipe"], queue["items"]]).encode()),
        "queue binding",
    )
    splits = load("splits")
    sources = []
    for ref, obs in zip(manifest["files"], entries, strict=True):
        check(ref["id"] == obs["id"], "wrong observation")
        cases = {x["kind"]: x for x in obs["cases"]}
        sources.append(dict(ref, variants=cases, **cases["missing"]))
    split(sources)
    check(len({r["id"] for r in sources}) == len(sources), "duplicate original")
    check(splits == {r["id"]: [r["group"], r["split"]] for r in sources}, "wrong split")
    expected = sample(sources)
    check(len(expected) == len(key["rows"]) == len(queue["items"]) == 80, "queue size")
    for r, saved in zip(expected, key["rows"], strict=True):
        check({k: v for k, v in r.items() if k != "variants"} == saved, "wrong method key")
    for r, item in zip(key["rows"][:n], queue["items"][:n], strict=True):
        check(
            r["batch"] == "pilot"
            and r["split"] == "test"
            and r["kind"] == "missing"
            and r["sha"] == r["id"]
            and r["base"] == "000000"
            and not r["suffix"],
            "wrong pilot",
        )
        check(packet(r) == item, "changed evidence or options")
        data = verify(ROOT / r["id"], r["id"])
        obs = json.loads(run(probe, data, args=["in/000000"]))
        pool = obs["ranked"] or []
        top = pool[0] if pool else {}
        logistic = max(
            pool, key=lambda x: predict(WEIGHTS, dict(x["Features"], bias=1)), default={}
        )
        mapped = dict(
            client=obs["name"] if obs["legacyCandidates"] else "",
            native=Path(obs["recovery"]).stem if obs["nativeCandidates"] else "",
            rules=top.get("Base", ""),
            logit=logistic.get("Base", ""),
        )
        check(
            mapped == r["names"]
            and r["policy"] == obs["policy"]
            and r["pool"] == list(dict.fromkeys(x["Base"] for x in pool)),
            "proposal mismatch",
        )
        scores = dict(
            client=obs["confidence"],
            native=obs["recovery_score"],
            rules=top.get("Score", 0),
            logit=predict(WEIGHTS, dict(logistic["Features"], bias=1)) if logistic else 0,
        )
        check(scores == r["scores"], "changed score")
        check(
            r["accept"]
            == dict(
                client=scores["client"] >= 0.75,
                native=scores["native"] >= 0.85,
                rules=obs["policy"]["Action"] == "accept",
                logit=None,
            ),
            "wrong action flags",
        )
        check(set(mapped.values()) - {""} <= set(item["options"]), "unshown proposal")


def records(review, queue, key, draft=False):
    check(len(queue["items"]) >= 30 and len(key["rows"]) >= 30, "short pilot")
    check(key["version"] == queue["version"], "version mismatch")
    check(
        review["count"] == 30 and bool(review.get("final")) != draft, "wrong pilot scope or status"
    )
    validate(review, dict(queue, items=queue["items"][:30]), not draft)
    data = []
    status = Counter()
    for r, item in zip(key["rows"][:30], queue["items"][:30], strict=True):
        a = review["answers"].get(item["token"])
        if not a or not a.get("done"):
            status["partial" if a else "absent"] += 1
            continue
        decision = a["decision"]
        status[decision] += 1
        if item["options"] and decision == "rated":
            check(a.get("revealed") is True, "unrevealed ratings")
        if decision != "rated":
            continue
        ratings = dict(zip(item["options"], a["grades"], strict=True))
        check(len(ratings) == len(item["options"]), "duplicate proposal")
        fav = item["options"][a["best"]] if a.get("best") is not None else None
        data.append(
            dict(
                r,
                ratings=ratings,
                preferred=fav,
                grade={m: ratings.get(name) for m, name in r["names"].items()},
            )
        )
    return data, status


def outcome(grades):
    """Preserve the original rubric. Unresolved values cannot be scored as wins or misses."""
    grades = list(grades)
    good = sum(g in (3, 4) for g in grades)
    bad = sum(g in (0, 1, 2) for g in grades)
    return dict(
        proposed=len(grades),
        useful=good,
        insufficient=grades.count(3),
        informative=grades.count(4),
        rejected=bad,
        misleading=grades.count(1),
        unresolved=grades.count(5),
        acceptance=rate(g in (3, 4) for g in grades if g != 5),
    )


def risks(rows, m):
    # A score threshold must include the entire tie. No document ID tie breaks.
    curve = []
    ranked = [x for x in rows if x["names"][m] and x["grade"][m] != 5]
    for t in sorted({x["scores"][m] for x in ranked}, reverse=True):
        chosen = [x for x in ranked if x["scores"][m] >= t]
        wrong = sum(x["grade"][m] < 3 for x in chosen)
        weak = sum(x["grade"][m] != 4 for x in chosen)
        curve.append(
            dict(
                threshold=t,
                n=len(chosen),
                errors=wrong,
                below_informative=weak,
                risk=round(wrong / len(chosen), 4),
                coverage=round(len(chosen) / len(rows), 4),
            )
        )
    return curve


def methods(rows):
    result = {}
    for m in METHODS:
        proposed = [x for x in rows if x["names"][m]]
        good = [x for x in proposed if x["grade"][m] in (3, 4)]
        silent = [x for x in rows if not x["names"][m]]
        frozen = [x for x in proposed if x["accept"][m]]
        result[m] = dict(
            **outcome(x["grade"][m] for x in proposed),
            coverage=rate(x["grade"][m] in (3, 4) for x in rows),
            coverage_all_planned=round(len(good) / 30, 4),
            informative_coverage=rate(x["grade"][m] == 4 for x in rows),
            preferred=sum(x["preferred"] == x["names"][m] for x in proposed),
            abstentions=len(silent),
            other_useful=sum(any(g in (3, 4) for g in x["ratings"].values()) for x in silent),
            repeated_output=len(proposed) - len({x["names"][m] for x in proposed}),
            strict_error_in_policy=(
                sum(x["grade"][m] in (0, 1, 2, 3) for x in frozen) if m != "logit" else None
            ),
            policy=outcome(x["grade"][m] for x in frozen) if m != "logit" else None,
            curve=risks(rows, m)
        )
        result[m]["abstention_unclassified"] = len(silent) - result[m]["other_useful"]
    return result


def pairs(rows):
    paired = {}
    for a, b in combinations(METHODS, 2):
        tally = Counter()
        for r in rows:
            if 5 in (r["grade"][a], r["grade"][b]):
                tally["uncertain"] += 1
                continue
            g, h = [r["grade"][m] in (3, 4) for m in (a, b)]
            tally["both" if g and h else a if g else b if h else "neither"] += 1
            if r["names"][a] and r["names"][a] == r["names"][b]:
                tally["same_proposal"] += 1
        paired[a + "-" + b] = tally
    return paired


def proxies(rows):
    results = defaultdict(Counter)
    for r in rows:
        ref = reference(r)
        for name, g in r["ratings"].items():
            if g == 5:
                continue
            label = "useful" if g >= 3 else "rejected"
            t = tokens(name)
            c = results[label]
            c["unique_shown"] += 1
            c["short_one_word"] += int(len(t) == 1)
            c["over_70_bytes"] += int(len(name.encode()) > 70)
            c["m2_shape"] += int(
                score(dict(required="", optional="", forbidden=""), name)["consistent"]
            )
            if ref:
                c["reference_available"] += 1
                c["any_reference"] += int(bool(words(name) & ref))
                c["all_reference"] += int(ref <= t)
                c["m2_surrogate"] += int(
                    score(dict(required=" ".join(ref), optional="", forbidden=""), name)["good"]
                )
    return results


def report(rows, status, draft, remaining, planned):
    bands = defaultdict(list)
    for r in rows:
        bands[r["policy"]["Name"]].append(r)
    stats = methods(rows)
    curves = {m: {x["n"]: x["errors"] for x in stats[m]["curve"]} for m in METHODS}
    matched = {}
    for m in METHODS:
        if m == "rules":
            continue
        matched[m] = [
            dict(n=k, rules=curves["rules"][k], other=curves[m][k])
            for k in sorted(curves["rules"].keys() & curves[m].keys())
        ]
    cause = Counter()
    shown = Counter()
    for row in rows:
        rule = row["names"]["rules"]
        if not rule:
            cause["quiet"] += 1
            if any(g in (3, 4) for g in row["ratings"].values()):
                cause["recoverable_silence"] += 1
                cause["recoverable_without_pool"] += int(not row["pool"])
                cause["recoverable_with_text"] += int(bool(row["preview"].strip()))
            if not row["ratings"]:
                cause["no_proposal_anywhere"] += 1
        if row["grade"]["rules"] == 3:
            cause["weak_top"] += 1
            cause["stronger_option"] += int(4 in row["ratings"].values())
            cause["better_inside_pool"] += int(any(row["ratings"].get(n) == 4 for n in row["pool"]))
        for name, grade in row["ratings"].items():
            if name not in row["names"].values():
                shown["audit_only"] += 1
                if grade == 1:
                    shown["misleading_extra"] += 1
                    shown["misleading_in_pool"] += int(name in row["pool"])
        if row["policy"]["Action"] == "review" and row["grade"]["rules"] in (3, 4):
            cause["useful_review"] += 1
    high = [x for x in remaining if x["policy"]["Name"] == "high"]
    different = [x for x in remaining if x["names"]["rules"] != x["names"]["logit"]]
    return dict(
        status="provisional-autosave" if draft else "final-export",
        planned=30,
        decisions=status,
        rated=len(rows),
        with_options=sum(bool(x["ratings"]) for x in rows),
        preferences=sum(bool(x["preferred"]) for x in rows),
        methods=stats,
        pairs=pairs(rows),
        bands={
            b: dict(
                files=len(group),
                **outcome(x["grade"]["rules"] for x in group if x["names"]["rules"])
            )
            for b, group in bands.items()
        },
        routing={
            k: outcome(
                x["grade"]["rules"]
                for x in rows
                if x["policy"]["Action"] == k and x["names"]["rules"]
            )
            for k in ("accept", "review", "extract", "consider-llm")
        },
        matched_errors=matched,
        proxy=proxies(rows),
        evidence=cause,
        extras=shown,
        bands_unfilled=sorted(set(("high", "medium", "low", "none")) - set(bands)),
        scope=dict(
            pilot=30, cohorts=len({x["group"] for x in rows}), thresholds="descriptive only"
        ),
        engine_output_full_queue={m: sum(bool(x["names"][m]) for x in planned) for m in METHODS},
        remaining=dict(
            n=len(remaining),
            high=len(high),
            ordinary_high=sum(x["batch"] == "full" for x in high),
            ordinary_disagreements=sum(x["batch"] == "full" for x in different),
            overlap=sum(x["policy"]["Name"] == "high" for x in different),
            rank_disagreements=sum(x["names"]["rules"] != x["names"]["logit"] for x in remaining),
        ),
    )


def main():
    parser = argparse.ArgumentParser(description=__doc__)
    parser.add_argument(
        "--draft", action="store_true", help="explicitly analyse completed autosave rows only"
    )
    parser.add_argument("--probe", type=Path, required=True, help="fresh static Go probe")
    args = parser.parse_args()
    queue, key = load("queue"), load("key")
    check(
        queue["version"]
        == key["version"]
        == sha(json.dumps([load("observations")["recipe"], queue["items"]]).encode()),
        "invalid queue",
    )
    folder = ROOT / queue["version"]
    exports = list(folder.glob("*.export.json"))
    if args.draft and exports:
        raise ValueError("use completed export")
    paths = (
        [p for p in folder.glob("*.json") if not p.name.endswith(".export.json")]
        if args.draft
        else exports
    )
    check(len(paths) == 1, "expected exactly one matching session")
    answers = json.loads(paths[0].read_text())
    rows, status = records(answers, queue, key, args.draft)
    check(bool(rows), "no completed ratings")
    audit(queue, key, load("observations"), load("manifest"), args.probe.read_bytes())
    result = report(rows, status, args.draft, key["rows"][30:], key["rows"][:30])
    result["validation"] = dict(
        bound_answers=sum(status.values()) - status["absent"],
        verified_originals=30,
        queue_rebuilt=True,
        probe_replayed=True,
        method_bindings=30 * len(METHODS),
        candidate_sets_verified=30,
        final_export=not args.draft,
        reviewer_count=1,
        purpose="descriptive pilot; no calibration, no tuning",
    )
    result["judgement_scope"] = (
        "Only completed rated originals. Shared options credit all matching engines."
    )
    result["candidate_counting"] = (
        "Per case, distinct displayed names for proxies; all matching methods for coverage."
    )
    result["utilities"] = (
        "3 or 4 per M3a. Grade 4 alone for informative coverage. Grade 5 unresolved."
    )
    result["completed"] = sum(status[x] for x in ("rated", "unknown", "inspect"))
    result["audit_summary"] = dict(
        grade_counts=Counter(str(g) for x in rows for g in x["ratings"].values()),
        same_top=sum(
            bool(x["names"]["rules"]) and x["names"]["rules"] == x["names"]["logit"] for x in rows
        ),
        silent_diagnostics=Counter(
            x["format"]
            for x in rows
            if not x["names"]["rules"] and any(g in (3, 4) for g in x["ratings"].values())
        ),
        secondary_rejected=Counter(
            x["format"]
            for x in rows
            for n, g in x["ratings"].items()
            if g == 1 and n not in x["names"].values()
        ),
        no_options_with_pixels=sum(
            not r["names"]["rules"]
            and not i["options"]
            and bool(i["image"])
            and answers["answers"].get(i["token"], {}).get("decision") == "rated"
            and answers["answers"][i["token"]].get("done", False)
            for r, i in zip(key["rows"][:30], queue["items"][:30], strict=True)
        ),
    )
    # Only aggregate counts/rates leave this function. Never attach answers, evidence or case keys.
    save(ROOT / "pilot.json", result)
    print("Private aggregate written. Source:", result["status"])


if __name__ == "__main__":
    main()
