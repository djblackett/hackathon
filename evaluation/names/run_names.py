"""Local only. Run with python3 -B evaluation/names/run_names.py PROBE [split] [private]."""

import csv, hashlib, io, json, os, re, subprocess, sys, tempfile, time, zipfile
from pathlib import Path

here = Path(__file__).resolve().parent
sys.path.insert(0, str(here.parent))
from run import pdf, modules


def fixture(r):
    s = r["content"]
    lines = s.split("|")
    ext = r["format"]
    if ext == "html":
        return f"<html><head><title>{lines[0]}</title></head><body><h1>{lines[1]}</h1><p>{lines[2]}</p></body></html>".encode()
    if ext == "pdf":
        if s == "SCAN":
            return pdf(
                [
                    "q 50 0 0 50 120 540 cm BI /W 1 /H 1 /BPC 8 /CS /RGB /F /AHx ID 00ff00> EI Q"
                ]
            )
        return pdf(
            [
                f"BT /F1 22 Tf 22 680 Td ({lines[0]}) Tj ET BT /F1 10 Tf 22 500 Td ({lines[1]}) Tj ET"
            ]
        )
    if ext in ("docx", "pptx"):
        buf = io.BytesIO()
        with zipfile.ZipFile(buf, "w") as z:
            if ext == "docx":
                z.writestr(
                    zipfile.ZipInfo("word/document.xml"),
                    f"<document><p><t>{s}</t></p></document>",
                )
            else:
                z.writestr(zipfile.ZipInfo("ppt/presentation.xml"), "<presentation/>")
                z.writestr(
                    zipfile.ZipInfo("ppt/slides/slide1.xml"),
                    f"<slide><t>{s}</t></slide>",
                )
        return buf.getvalue()
    if ext == "bin":
        return bytes.fromhex(s)
    return "\n".join(lines).encode()


def tokens(s):
    return set(re.findall(r"[^\W_]+", s.casefold()))


def score(r, name):
    words = tokens(name)
    core = tokens(r["required"])
    allowed = core | tokens(r["optional"])
    coverage = len(core & words) / max(1, len(core))
    precision = len(words & allowed) / max(1, len(words))
    bad = bool(words & tokens(r["forbidden"]))
    verbose = len(name.encode()) > 70 or len(words - allowed) > 2
    good = bool(
        core and coverage == 1 and precision >= 0.65 and not bad and not verbose
    )
    return dict(
        good=good,
        coverage=coverage,
        precision=precision,
        bad=bad,
        verbose=verbose,
        consistent=bool(
            name and len(name.encode()) <= 80 and re.fullmatch(r"[\w-]+", name)
        ),
    )


def mean(vals):
    a = [x for x in vals if x is not None]
    return round(sum(a) / len(a), 4) if a else None


def summarize(rows):
    accepted = [x for x in rows if x["accept"]]
    possible = [x for x in rows if x["possible"]]
    impossible = [x for x in rows if not x["possible"]]
    return dict(
        n=len(rows),
        possible=len(possible),
        accepted=len(accepted) if rows[0]["accept"] is not None else None,
        accuracy=mean(x["good"] for x in accepted),
        correct_abstention=mean(x["abstain"] for x in impossible),
        unnecessary_abstention=mean(x["abstain"] for x in possible),
        missed_accept=mean(
            not x["accept"] and x["good"] for x in rows if x["accept"] is not None
        ),
        **{
            k: mean(x[k] for x in rows)
            for k in (
                "good",
                "coverage",
                "precision",
                "bad",
                "verbose",
                "consistent",
                "ceiling",
                "accept",
                "false_confidence",
                "more",
                "llm",
                "extracted",
                "subject",
                "selected",
            )
        },
    )


def cases(private):
    seen = {}
    with open(private / "cases.tsv" if private else here / "cases.tsv") as f:
        rows = list(csv.DictReader(f, delimiter="\t"))
    if not private:
        for file, required in [
            ("ascii85_flate_chain", "hello chained filters"),
            ("ascii85_zero_group", "hello ascii85"),
        ]:
            rows.append(
                dict(
                    split="dev",
                    category="parser",
                    group="filters",
                    format="pdf",
                    required=required,
                    optional="",
                    forbidden="draft",
                    content=file,
                    provenance="synthetic-public",
                )
            )
    for i, r in enumerate(rows):
        if not r["group"].strip() or r["split"] not in ("dev", "cal", "test"):
            raise ValueError("missing family or invalid split")
        if private:
            if not r["required"].strip():
                raise ValueError("use - for an unnameable document")
            path = (private / r["content"]).resolve()
            if not (
                path.is_relative_to(private)
                and path.is_file()
                and path.stat().st_size <= 16000000
            ):
                raise ValueError("invalid private path")
            data = path.read_bytes()
            if r["provenance"] not in (
                "human-authored",
                "human-verified",
                "synthetic",
                "LLM-generated",
            ):
                raise ValueError("invalid provenance")
        elif r["group"] == "filters":
            module, version = re.search(
                r"^\s*(github.com/[^ ]+/pdf) (v\S+)",
                (here.parents[1] / "go.mod").read_text(),
                re.M,
            ).groups()
            data = (
                modules
                / (module + "@" + version)
                / "testdata"
                / (r["content"] + ".pdf")
            ).read_bytes()
        else:
            data = fixture(r)
        digest = hashlib.sha256(data).hexdigest()
        # Private content holds a path. Opaque numeric paths reveal no layout.
        keys = [("hash", digest), ("family", r["group"])]
        text = r["content"]
        if private:
            text = ""
            if b"\x00" not in data[:16384]:
                try:
                    text = data[:16384].decode("utf-8-sig")
                except UnicodeDecodeError:
                    pass
        if text.strip():
            normalized = re.sub(r"\d+", "#", " ".join(text.casefold().split()))
            keys.append(("template", normalized))
        for key in keys:
            if seen.setdefault(key, r["split"]) != r["split"]:
                raise ValueError("split leakage")
        r.update(
            id=i,
            sha=digest,
            possible=r["required"] != "-",
            provenance=r.get("provenance", "synthetic"),
            example=r.get(
                "example",
                (
                    r["required"].replace(" ", "-") + "." + r["format"]
                    if r["required"] != "-"
                    else ""
                ),
            ),
        )
        yield r, data


def observe(probe, split, private):
    records = []
    with tempfile.TemporaryDirectory() as d:
        for r, data in cases(private):
            if r["split"] not in ("dev", split) and split != "all":
                continue
            if not re.fullmatch("[a-z0-9]+", r["format"]):
                raise ValueError("bad extension")
            path = Path(d) / ("000000." + r["format"])
            path.write_bytes(data)
            env = dict(PATH="", HOME=d, M2_PROBE="1")
            if not private and r["content"] in ("OCR", "ImageDescription"):
                env["M2_REPLAY"] = r["content"]
            start = time.perf_counter()
            result = subprocess.run(
                [probe, path], capture_output=True, timeout=12, check=True, env=env
            )
            r["ms"] = 1000 * (time.perf_counter() - start)
            records.append((r, json.loads(result.stdout)))
            path.unlink()
    return records


def evaluate(records, weights):
    import model

    methods = {}
    for r, o in records:
        for method, name, scorekey, names in [
            (
                "client",
                o["name"],
                "confidence",
                [x["Filename"] for x in o["legacyCandidates"] or []],
            ),
            (
                "native",
                os.path.splitext(o["recovery"])[0],
                "recovery_score",
                o["nativeCandidates"] or [],
            ),
        ]:
            accept = o[scorekey] >= (0.75 if method == "client" else 0.85)
            row = score(r, name)
            row.update(
                id=r["id"],
                category=r["category"],
                format=r["format"],
                possible=r["possible"],
                accept=accept,
                abstain=not names,
                more=not accept,
                llm=o["eligible"] if method == "client" and not accept else None,
                false_confidence=accept and not row["good"],
                extracted=(
                    o["extracted"]
                    if method == "client"
                    else bool(o["preview"] or o["signals"] or o["metadata"])
                ),
                subject=row["coverage"] >= 0.5,
                selected=row["good"],
                ceiling=any(score(r, n)["good"] for n in names),
            )
            methods.setdefault(method, []).append(row)
    for method, row in model.compare(records, weights, score):
        methods.setdefault(method, []).append(row)
    return methods


if __name__ == "__main__":
    split = sys.argv[2] if len(sys.argv) > 2 else "dev"
    if split not in ("dev", "cal", "test", "all"):
        raise ValueError("unknown split")
    private = Path(sys.argv[3]).resolve() if len(sys.argv) > 3 else None
    records = observe(Path(sys.argv[1]).resolve(), split, private)
    report = dict(version=1, seed=None, provisional=True)
    import model

    weights = model.fit(records, score)
    report["weights"] = weights
    import metrics

    for group in sorted(set(r["split"] for r, o in records)):
        subset = [(r, o) for r, o in records if r["split"] == group]
        results = {}
        for method, rows in evaluate(subset, weights).items():
            if method == "rules":
                policy = metrics.policy(rows, subset)
                report[group + "_policy"] = policy
                report[group + "_cost"] = metrics.costs(subset)
            elif method not in ("client", "native"):
                for row in rows:
                    for k in ("accept", "more", "false_confidence"):
                        row[k] = None
            results[method] = dict(total=summarize(rows))
            if method in ("client", "native"):
                results[method]["thresholds"] = metrics.baseline_curve(
                    method, rows, subset
                )
            if method.startswith("drop_"):
                continue
            for key in ("category", "format"):
                results[method][key] = {
                    v: summarize([x for x in rows if x[key] == v])
                    for v in sorted(set(x[key] for x in rows))
                }
        report[group] = dict(
            results=results,
            ms=sum(r["ms"] for r, o in subset),
            manifest=[
                {
                    k: r[k]
                    for k in ("id", "sha", "provenance", "format", "group", "category")
                }
                for r, o in subset
            ],
        )
    print(json.dumps(report, sort_keys=True, indent=2))
    metrics.write_summary(report, sys.stderr)
