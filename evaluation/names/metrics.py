from collections import Counter
from statistics import mean


def policy(rows, records):
    by_id = {r["id"]: o["policy"] for r, o in records}
    for row in rows:
        decision = by_id[row["id"]]
        row.update(
            band=decision["Name"],
            action=decision["Action"],
            accept=decision["Action"] == "accept",
            more=decision["Action"] != "accept",
            llm=decision["Eligible"],
            false_confidence=decision["Action"] == "accept" and not row["good"],
        )
    curve = []
    bins = []
    chosen = []
    for band in ("high", "medium", "low", "none"):
        members = [x for x in rows if x["band"] == band]
        if not members:
            continue
        bins.append(
            dict(band=band, n=len(members), observed=mean(x["good"] for x in members))
        )
        if band != "none":
            chosen.extend(members)
            curve.append(
                dict(
                    through=band,
                    coverage=len(chosen) / len(rows),
                    risk=mean(not x["good"] for x in chosen),
                )
            )
    return dict(
        actions=Counter(x["action"] for x in rows),
        reliability=bins,
        risk_coverage=curve,
    )


def costs(records):
    return dict(
        count=len(records),
        generate_us=mean(o["generate_ns"] / 1000 for r, o in records),
        rank_us=mean(o["rank_ns"] / 1000 for r, o in records),
        probe_per_second=1000 / mean(r["ms"] for r, o in records),
    )


def write_summary(report, stream):
    import functools, builtins

    print = functools.partial(builtins.print, file=stream)
    print("# Provisional M2 comparison")
    for group in ("dev", "cal", "test"):
        if group not in report:
            continue
        print("\n##", group, "\n")
        print(
            "|Method|Good|Candidate ceiling|Accepted|Precision on accepted|False accepts / all|"
        )
        print("|---|---:|---:|---:|---:|---:|")
        for name, res in report[group]["results"].items():
            m = res["total"]

            def pct(k):
                return f"{m[k]:.1%}" if m[k] is not None else "—"

            print(
                "|",
                name,
                "|",
                pct("good"),
                "|",
                pct("ceiling"),
                "|",
                m["accepted"] if m["accepted"] is not None else "—",
                "|",
                pct("accuracy"),
                "|",
                pct("false_confidence"),
                "|",
            )


def baseline_curve(method, rows, records):
    """Rank-only diagnostics. Tied scores move together."""
    key = "confidence" if method == "client" else "recovery_score"
    samples = [(o[key], x["good"]) for x, (r, o) in zip(rows, records, strict=True)]
    assert all(x["id"] == r["id"] for x, (r, o) in zip(rows, records, strict=True))
    curve = []
    for floor in sorted(
        {value for value, y in samples} | {0.55, 0.75, 0.85}, reverse=True
    ):
        chosen = [good for value, good in samples if value >= floor]
        curve.append(
            dict(
                threshold=floor,
                accepted=len(chosen),
                coverage=len(chosen) / len(rows),
                mistakes=chosen.count(False),
                risk=chosen.count(False) / len(chosen) if chosen else None,
            )
        )
    return curve
