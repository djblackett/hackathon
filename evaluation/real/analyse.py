"""Aggregate by original, never by variant. Keep unblinding output private."""

from collections import Counter, defaultdict
from itertools import combinations
from statistics import mean
from pathlib import Path
import json
import re
from corpus import ROOT, save
from serve import validate

METHODS = ("client", "native", "rules", "logit")


def rate(values):
    values = [x for x in values if x is not None]
    return round(mean(values), 4) if values else None


def baseline(rows):
    summary = {"n": len(rows), "worker_errors": sum(bool(r.get("error")) for r in rows)}
    for m in METHODS:
        proposed = [r for r in rows if r["names"][m]]
        summary[m] = dict(
            proposed=len(proposed),
            accepted=(
                sum(r.get("accept", {}).get(m) is True for r in proposed) if m != "logit" else None
            ),
        )
    summary["pairs"] = {
        a + "-" + b: sum(r["names"][a] != r["names"][b] for r in rows)
        for a, b in combinations(METHODS, 2)
    }
    return summary


def reference(row):
    if row["family"].startswith("NapierOne/"):
        return set()
    text = row.get("title") or Path(row["filename"]).stem
    return words(text)


def words(s):
    return set(re.findall(r"[^\W\d_]{3,}", s.casefold())) - set(
        "the and with for les des sur une from".split()
    )


def provisional(manifest, observed, splits):
    rows = []
    for ref, entry in zip(manifest["files"], observed["rows"], strict=True):
        if entry["id"] != ref["id"]:
            raise ValueError("stale observations")
        for case in entry["cases"]:
            rows.append(dict(case, split=splits[ref["id"]][1], reference=reference(ref)))
    main = [r for r in rows if r["kind"] == "missing"]
    report = dict(
        freeze=observed["freeze"],
        corpus=manifest["version"],
        human="pending",
        originals=len(main),
        cases=len(rows),
        bytes=sum(r["bytes"] for r in main),
        categories=Counter(r["category"] for r in manifest["files"]),
        formats=Counter(r["format"] for r in manifest["files"]),
        primary=baseline(main),
        variants={},
        splits={},
        cli={},
        proxy={},
    )
    for k in sorted(set(r["kind"] for r in rows)):
        report["variants"][k] = baseline([r for r in rows if r["kind"] == k])
    for split in ["dev", "cal", "test"]:
        cohort = [r for r in main if r["split"] == split]
        report["splits"][split] = baseline(cohort)
        eligible = [r for r in cohort if r["reference"]]
        report["proxy"][split] = dict(
            n=len(eligible),
            any_reference_word={
                m: rate(bool(words(r["names"][m]) & r["reference"]) for r in eligible)
                for m in METHODS
            },
        )
    for metric in ("parsed", "native_ok"):
        report[metric] = sum(r.get(metric, False) for r in main)
    for mode, m in [("client", "client"), ("recovername", "native")]:
        report["cli"][mode] = dict(
            status=Counter(r["cli"][mode]["status"] for r in main),
            planned_same_base=sum(
                r["cli"][mode]["status"] == "planned" and r["cli"][mode]["name"] == r["names"][m]
                for r in main
            ),
        )
    return report


def judgement(row, item, answer):
    decision = answer["decision"]
    # An individual unspecified grade cannot support whole-file paired metrics.
    if decision == "inspect" or (decision == "rated" and 5 in answer["grades"]):
        return None
    ratings = (
        dict(zip(item["options"], answer["grades"], strict=True)) if decision == "rated" else {}
    )
    valid = {k for k, v in ratings.items() if v in (3, 4)}
    preferred = (
        item["options"][answer["best"]]
        if decision == "rated" and answer.get("best") is not None
        else None
    )
    pool = set(row["pool"])
    return dict(
        row=row,
        unknown=decision == "unknown",
        grades=ratings,
        useful={m: n in valid for m, n in row["names"].items()},
        preferred=preferred,
        possible=bool(valid & pool),
        complete=pool <= {k for k, v in ratings.items() if v != 5},
    )


def curve(rows, m):
    ranked = sorted(
        (x for x in rows if x["row"]["names"][m]),
        key=lambda x: (-x["row"]["scores"][m], x["row"]["id"]),
    )
    return [
        dict(
            n=k, coverage=round(k / len(rows), 4), risk=rate(not r["useful"][m] for r in ranked[:k])
        )
        for k in range(1, len(ranked) + 1)
    ]


def summarize(rows):
    answerable = [x for x in rows if not x["unknown"]]
    possible = [x for x in answerable if x["possible"]]
    result = dict(
        n=len(rows),
        unidentifiable=len(rows) - len(answerable),
        methods={},
        paired={},
        multiple=sum(sum(x["useful"].values()) >= 2 for x in answerable),
        none=sum(not any(x["useful"].values()) for x in answerable),
        pool_lower=rate(x["possible"] for x in answerable),
        pool_upper=rate(x["possible"] or not x["complete"] for x in answerable),
    )
    for m in METHODS:
        named = [x for x in answerable if x["row"]["names"][m]]
        accepted = [x for x in rows if x["row"]["accept"][m] and x["row"]["names"][m]]
        silent = [x for x in rows if not x["row"]["names"][m]]
        result["methods"][m] = dict(
            accurate_informative=rate(
                x["grades"].get(x["row"]["names"][m]) == 4 for x in answerable
            ),
            acceptable=rate(x["useful"][m] for x in answerable),
            acceptable_given_proposal=rate(x["useful"][m] for x in named),
            preferred=rate(
                x["preferred"] == x["row"]["names"][m] for x in answerable if x["preferred"]
            ),
            selection=rate(x["useful"][m] for x in possible) if m in ("rules", "logit") else None,
            accepted=len(accepted) if m != "logit" else None,
            false_confidence=rate(not x["useful"][m] for x in accepted),
            silent=len(silent),
            correct_abstention=rate(x["unknown"] for x in silent),
            unknown_recall=rate(not x["row"]["names"][m] for x in rows if x["unknown"]),
            appropriate_action=rate(
                x["unknown"] if not x["row"]["names"][m] else x["useful"][m] for x in rows
            ),
        )
    for a, b in combinations(METHODS, 2):
        result["paired"][a + "-" + b] = Counter(
            (
                "both"
                if x["useful"][a] and x["useful"][b]
                else a if x["useful"][a] else b if x["useful"][b] else "neither"
            )
            for x in answerable
        )
    return result


def detail(rows):
    result = summarize(rows)
    for key in ["format", "category", "kind"]:
        result[key] = {
            v: summarize([x for x in rows if x["row"][key] == v])
            for v in sorted({x["row"][key] for x in rows})
        }
    curves = {m: curve(rows, m) for m in METHODS}
    result["risk_coverage"] = curves
    # Omit ties from directional counts, keep them in the paired table.
    for m in ("client", "native", "logit"):
        pairs = [x for x in rows if not x["unknown"] and x["useful"]["rules"] != x["useful"][m]]
        result.setdefault("direction", {})[m] = dict(
            discordant=len(pairs), rules_wins=sum(x["useful"]["rules"] for x in pairs)
        )
    result["bands"] = {
        b: dict(n=len(group), acceptable=rate(x["useful"]["rules"] for x in group))
        for b in ("high", "medium", "low", "none")
        if (group := [x for x in rows if x["row"]["policy"].get("Name") == b])
    }

    result["matched"] = [
        dict(n=i + 1, coverage=c[0]["coverage"], risk={m: p["risk"] for m, p in zip(METHODS, c)})
        for i, c in enumerate(zip(*curves.values()))
    ]
    examples = defaultdict(list)
    for x in rows:
        r = x["row"]
        good = x["useful"]
        for m in ["native", "client"]:
            if good["rules"] != good[m]:
                examples[("gain_over_" if good["rules"] else "loss_to_") + m].append(r["id"])
        if not any(good.values()) and not x["unknown"]:
            examples["all_missed"].append(r["id"])
        if not r["preview"].strip() or not r["parsed"]:
            examples["limited_extraction"].append(r["id"])
        if x["unknown"] and r["policy"]["Action"] != "accept":
            examples["appropriate_caution"].append(r["id"])
        if r["accept"]["rules"] and not good["rules"]:
            examples["unsafe_accept"].append(r["id"])
        if x["possible"] and not good["rules"]:
            examples["selection_miss"].append(r["id"])
        if not x["possible"] and x["complete"] and not x["unknown"]:
            examples["generation_miss"].append(r["id"])
    result["examples"] = examples
    return result


def human(queue, key, exports):
    if queue["version"] != key["version"]:
        raise ValueError("different key")
    seen = set()
    votes = defaultdict(list)
    groups = defaultdict(list)
    decisions = defaultdict(Counter)
    for review in exports:
        validate(review, queue, True)
        if review["reviewer"] in seen:
            raise ValueError("duplicate reviewer")
        seen.add(review["reviewer"])
        for r, item in zip(key["rows"], queue["items"], strict=True):
            a = review["answers"].get(item["token"])
            if not a:
                continue
            cohort = r["sample"]
            decisions[cohort][a["decision"]] += 1
            x = judgement(r, item, a)
            if x:
                groups[cohort, review["reviewer"]].append(x)
                votes[cohort, r["id"]].append(x)
    report = dict(reviewers=len(seen), decisions=decisions, by_reviewer={}, agreement={})
    for (cohort, reviewer), rows in groups.items():
        report["by_reviewer"].setdefault(cohort, {})[reviewer] = detail(rows)
    for cohort in decisions:
        pairs = [
            (a, b) for (s, _), v in votes.items() if s == cohort for a, b in combinations(v, 2)
        ]
        report["agreement"][cohort] = dict(
            pairs=len(pairs),
            identifiability=rate(a["unknown"] == b["unknown"] for a, b in pairs),
            binary=rate(
                (a["grades"][n] in (3, 4)) == (b["grades"][n] in (3, 4))
                for a, b in pairs
                for n in a["grades"].keys() & b["grades"].keys()
            ),
        )
    report["seconds"] = {
        r["reviewer"]: sum(a["seconds"] for a in r["answers"].values()) for r in exports
    }
    return report


def main():
    def load(name):
        return json.loads((ROOT / (name + ".json")).read_text())

    queue = load("queue")
    key = load("key")
    report = provisional(load("manifest"), load("observations"), load("splits"))
    if queue["version"] != key["version"]:
        raise ValueError("wrong answer key")
    report["queue_version"] = queue["version"]
    report["source_count"] = Counter(r["family"].split("/")[0] for r in load("manifest")["files"])
    report["queue"] = Counter(r["batch"] for r in key["rows"])
    folder = ROOT / queue["version"]
    exports = [json.loads(p.read_text()) for p in sorted(folder.glob("*.export.json"))]
    if exports:
        report["human"] = human(queue, key, exports)
    save(ROOT / "analysis.json", report)
    print("Human validation", "pending" if not exports else "reviewed sessions only")
    print("Local report", ROOT / "analysis.json")


if __name__ == "__main__":
    main()
