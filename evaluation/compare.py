"""Join isolated runs. Keep metrics and hashes, never original text or paths."""

import json
import math
import statistics
import sys
from pathlib import Path


def rows(path):
    samples = {}
    for row in map(json.loads, Path(path).read_text().splitlines()):
        key = (row["id"], row["suffix"])
        if key in samples:
            raise ValueError(key)
        samples[key] = row
    return samples


def rate(rows, test):
    n = len(rows)
    count = sum(bool(test(r)) for r in rows)
    if not n:
        return {"n": 0}
    p = count / n
    z = 1.96
    center = (p + z * z / (2 * n)) / (1 + z * z / n)
    radius = z * math.sqrt(p * (1 - p) / n + z * z / (4 * n * n)) / (1 + z * z / n)
    return {
        "hits": count,
        "n": n,
        "pct": round(100 * p, 2),
        "wilson95": [
            round(100 * (center - radius), 2),
            round(100 * (center + radius), 2),
        ],
    }


def family(ext, items):
    if ext is None:
        return None
    for x in items:
        if x["format_expected"] == ext:
            return x["expected"]
    return None


def metrics(values):
    single = [x for x in values if not x["suffix"]]
    pdf = [x for x in single if x["expected"] == "pdf"]
    text = [x for x in pdf if x["phrase"] and x["id"] != "damaged"]
    labelled = [x for x in single if x["phrase"]]
    summary = {}
    for cohort, items in [
        ("no_suffix", single),
        (
            "misleading",
            [
                r
                for r in values
                if r["suffix"] == ".txt" and r["format_expected"] != "txt"
            ],
        ),
        ("correct", [r for r in values if r["suffix"] == "." + r["format_expected"]]),
    ]:
        summary[cohort] = {
            "family": rate(items, lambda x: x.get("family") == x["expected"]),
            "format": rate(
                items,
                lambda x: x.get("format") == x["format_expected"]
                and not x.get("failure"),
            ),
        }
    summary.update(
        {
            "client_parser": rate(single, lambda x: x.get("parsed")),
            "recovery_without_error": rate(single, lambda x: x.get("native_ok")),
            "phrase": rate(labelled, lambda x: x.get("text_match")),
            "recovery_phrase": rate(labelled, lambda x: x.get("preview_match")),
            "client_name": rate(labelled, lambda x: x.get("name_hit")),
            "recovery_name": rate(labelled, lambda x: x.get("recovery_hit")),
            "pdf_readable": rate(text, lambda x: x.get("readable")),
            "pdf_preview": rate(text, lambda x: x.get("preview_readable")),
            "pdf_layout": rate(text, lambda x: x.get("pdf_layout")),
            "pdf_phrase": rate(text, lambda x: x.get("text_match")),
            "pdf_recovery_phrase": rate(text, lambda x: x.get("preview_match")),
            "pdf_no_parser_error": rate(pdf, lambda x: x.get("parsed")),
            "columns_in_order": rate(
                [x for x in single if x["id"] == "columns"], lambda x: x.get("ordered")
            ),
            "pdf_native_raw": rate(text, lambda x: x.get("text_chars", 0) > 0),
            "weak_or_no_text": sum(x.get("text_chars", 0) == 0 for x in single),
            "pdf_title": rate(
                [x for x in pdf if x.get("title_ok") is not None],
                lambda x: x.get("title_ok"),
            ),
            "legacy_properties": rate(
                [x for x in single if x["id"].startswith("ole-")],
                lambda x: any(
                    "SummaryInformation:" in k for k in x.get("properties", [])
                ),
            ),
            "failures": [x["id"] for x in single if "failure" in x],
        }
    )
    for key in (
        "detect_us",
        "client_us",
        "native_us",
        "rss_kib",
        "wall_ms",
        "plain_us",
        "mime_us",
    ):
        for cohort, inputs in [("all", single), ("pdf", pdf)]:
            stats = sorted(x[key] for x in inputs if key in x)
            if stats:
                summary[cohort + "_" + key] = dict(
                    median=statistics.median(stats),
                    p95=stats[math.ceil(0.95 * len(stats)) - 1],
                    peak=max(stats),
                )
    if any("mime" in x for x in single):
        summary["signature_format"] = rate(
            single, lambda x: x.get("mime") == x["format_expected"]
        )
        summary["signature_family"] = rate(
            single, lambda x: family(x.get("mime"), single) == x["expected"]
        )

    return summary


def compare(paths):
    sets = [rows(p) for p in paths]
    before, after, plain, reference = sets
    if before.keys() != after.keys() or len(before) != 150:
        raise ValueError("primary coverage mismatch")
    if plain.keys() != reference.keys() or plain.keys() != {
        k for k in before if not k[1]
    }:
        raise ValueError("comparator coverage mismatch")
    entries = []
    for key in sorted(before):
        x = before[key]
        row = {
            k: x[k]
            for k in [
                "id",
                "suffix",
                "sha256",
                "size",
                "phrase",
                "expected",
                "format_expected",
            ]
        }
        for engine, samples in zip(["m0", "m1", "plain", "reference"], sets):
            if key not in samples:
                continue
            y = samples[key]
            if row["sha256"] != y["sha256"]:
                raise ValueError(key)
            result = {
                k: v
                for k, v in y.items()
                if k not in row
                and k not in ["name", "recovery", "warnings", "phrase"]
                and v is not None
            }
            result["warnings"] = len(y.get("warnings") or [])
            row[engine] = result

        entries.append(row)
    summary = dict(
        zip(
            ["m0", "m1", "plain", "reference"],
            map(lambda r: metrics(list(r.values())), sets),
        )
    )
    # The PDF-only and optional MIME/WASM adapters do not produce names.
    for tool in ("plain", "reference"):
        summary[tool] = {
            key: v
            for key, v in summary[tool].items()
            if key
            in (
                "pdf_readable",
                "pdf_phrase",
                "pdf_native_raw",
                "columns_in_order",
                "failures",
                "signature_format",
                "signature_family",
            )
            or key.startswith(("pdf_wall", "pdf_rss", "pdf_plain", "all_mime"))
        }
    values = [case for case in entries if not case["suffix"]]

    def combined(case):
        result = case["m1"]
        if result.get("family") != "unknown":
            return result.get("format")
        return case["reference"].get("mime")

    summary["hybrid"] = {
        "format": rate(values, lambda x: combined(x) == x["format_expected"]),
        "family": rate(values, lambda x: family(combined(x), values) == x["expected"]),
    }
    return {"summary": summary, "cases": entries}


if __name__ == "__main__":
    json.dump(
        compare(sys.argv[1:]), sys.stdout, ensure_ascii=False, separators=(",", ":")
    )
    print()
