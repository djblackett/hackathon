"""Compare recognition policies over the local corpus.

    evaluate.py run SPLIT[,SPLIT] POLICY[,POLICY] [WORKERS] [GROUPS]     writes .m3-ocr/results/eval/
    evaluate.py routing|naming|rated                  smaller summaries
    evaluate.py publish                               writes evaluation/results/m4b-1.json
    evaluate.py report SPLIT[,SPLIT] [POLICIES]       prints aggregates as JSON

Policies: legacy (the M4a binary with --ocr --ocr-pdf), always, routed,
adaptive (the shipped default), and small, tiny, latin (PP-OCR through the
optional worker with routing), and both, both-tiny (PP-OCR only where
Tesseract finds too little). Reports hold counts only, never file text.
"""

import json
import os
import re
import subprocess
import sys
import time
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE))
from score import compare, summary, tokens

ROOT = HERE.parents[1] / ".m3-ocr"
OUT = ROOT / "results/eval"
WORKER = f"{ROOT}/venv/bin/python -P {HERE}/worker.py "
POLICIES = {
    "always": ["-always", "-plain"], "routed": ["-plain"], "adaptive": [],
    "small": ["-alone", "-command", WORKER + "small"], "tiny": ["-alone", "-command", WORKER + "tiny"], "latin": ["-alone", "-command", WORKER + "latin"],
    "both": ["-command", WORKER + "small"], "both-tiny": ["-command", WORKER + "tiny"],
}
FORMATS = {"rot90", "rot180", "rot270", "skew3", "skew8", "small", "faint", "blur", "speckle", "shadow", "dark", "border", "jpeg12"}


def env():
    e = dict(os.environ, TESSDATA_PREFIX=str(ROOT / "tessdata"), OMP_NUM_THREADS="1")
    e["PATH"] = f"{ROOT}/tools/linux/bin:" + e["PATH"]
    return e


def manifest(splits):
    return [r for r in json.loads((ROOT / "manifest.json").read_text()) if r["split"] in splits]


def legacy(rows):
    """Run the previous release on copies, one scan per small folder."""
    base = ROOT / "results/legacy"
    # That release cleared the environment, so Tesseract always used four
    # threads. A wrapper limits it to one here, which changes no output.
    single = env()
    single["PATH"] = f"{ROOT}/shim:" + single["PATH"]
    parts = defaultdict(list)
    for i, r in enumerate(rows):
        parts[i % 12].append(r)

    def scan(item):
        n, part = item
        d = base / str(os.getpid()) / str(n)
        d.mkdir(parents=True)
        names = {}
        for r in part:
            t = d / (str(len(names)) + Path(r["path"]).suffix)
            os.link(ROOT / r["path"], t)
            names[str(t)] = r["path"]
        plan = d.parent / f"{n}.json"
        subprocess.run([ROOT / "bin/recovername-m4a", "scan", "--out", plan, "--ocr", "--ocr-pdf", d], env=single, check=True, stdout=subprocess.DEVNULL)
        p = subprocess.run([ROOT / "bin/probe", "-plan", plan], capture_output=True, check=True)
        out = [json.loads(l) for l in p.stdout.splitlines()]
        for o in out:
            o["path"] = str(ROOT / names[o["path"]])
        return out

    with ThreadPoolExecutor(12) as pool:
        return [o for part in pool.map(scan, parts.items()) for o in part]


def run(splits, policies, workers="12", groups=""):
    rows = [r for r in manifest(splits.split(",")) if not groups or r["group"] in groups.split(",")]
    OUT.mkdir(parents=True, exist_ok=True)
    for p in policies.split(","):
        t = time.perf_counter()
        if p == "legacy":
            found = legacy(rows)
            with ThreadPoolExecutor(12) as pool:
                list(pool.map(as_before, [r["path"] for r in rows if "words" in r]))
        else:
            r = subprocess.run([os.environ.get("PROBE", ROOT / "bin/probe"), "-workers", workers, *POLICIES[p]], input="\n".join(str(ROOT / r["path"]) for r in rows).encode(), stdout=subprocess.PIPE, env=env(), check=True)
            found = [json.loads(l) for l in r.stdout.splitlines()]
        assert len(found) == len(rows), (p, len(found), len(rows))
        for s in splits.split(","):
            keep = {str(ROOT / r["path"]) for r in rows if r["split"] == s}
            (OUT / f"{s}-{p}.jsonl").write_text("".join(json.dumps(f) + "\n" for f in found if f["path"] in keep))
        print(f"{p}: {len(found)} files in {time.perf_counter() - t:.0f}s", flush=True)


def as_before(path):
    """What the previous release recognised: the stored file, English only."""
    from engines import ENGINES, TESSERACT, read_tsv

    cache = ROOT / "results/explore/as-before" / (path.replace("/", "_") + ".json")
    if not cache.exists():
        p = subprocess.run([TESSERACT, ROOT / path, "stdout", "-l", "eng", "-c", "tessedit_create_tsv=1"], capture_output=True, timeout=120,
                           env=dict(PATH="/usr/bin", OMP_THREAD_LIMIT="1", TESSDATA_PREFIX=str(ROOT / "tessdata"), LANG="C"))
        cache.parent.mkdir(parents=True, exist_ok=True)
        cache.write_text(json.dumps(read_tsv(p.stdout)))
    return json.loads(cache.read_text())


def load(split, policy):
    return {f["path"]: f for f in map(json.loads, (OUT / f"{split}-{policy}.jsonl").read_text().splitlines())}


def size(path):
    from PIL import Image

    with Image.open(path) as im:
        return im.size


def near(name, heading):
    a, b = Counter(tokens(re.sub(r"[-_&'’.,/()]", " ", name))), Counter(tokens(re.sub(r"[-_&'’.,/()]", " ", heading)))
    return (a & b).total() / max(1, b.total()), (a & b).total() / max(1, a.total())


def supported(name, text):
    a, b = set(tokens(name.replace("-", " "))), set(tokens(re.sub(r"[-_&'’.,/()]", " ", text)))
    return len(a & b) / max(1, len(a))


def judge(r, f):
    """Counts for one file. Uses the labels where the group has them."""
    c = Counter(files=1)
    reading = f.get("reading") or {}
    steps = reading.get("steps") or []
    calls = [s for s in steps if s["action"] in ("read", "retry")]
    c["calls"], c["retries"] = len(calls), sum(s["action"] == "retry" for s in calls)
    c["used_ocr"] = bool(calls) or bool(f.get("ocr"))
    c["outcome:" + reading.get("outcome", "none")] += 1
    names = f.get("names") or []
    good = [n for n in names if n["class"] == "informative"]
    c["empty"], c["review"], c["accept"], c["extract"] = not good, f["action"] == "review", f["action"] == "accept", f["action"] == "extract"
    text = r.get("text") or " ".join(w["text"] for w in r.get("words", []))
    if r.get("headings"):
        c["titled"] = 1
        fit = [max((near(n["base"], h) for h in r["headings"]), default=(0, 0)) for n in good]
        ok = [a >= 0.6 and b >= 0.5 for a, b in fit]
        c["title_top"], c["title_any"] = bool(ok and ok[0]), any(ok)
    facts = f.get("facts") or []
    for key, role in (("date", "date"), ("reference", "identifier")):
        if r.get(key):
            want = r[key]
            if key == "date" and (m := re.fullmatch(r"(\d\d)[/.-](\d\d)[/.-](\d{4})", want)):
                want = f"{m[3]}-{m[2]}-{m[1]}"
            got = [x["text"] for x in facts if x["role"] == role]
            c[key + "s"], c[key + "_right"], c[key + "_wrong"] = 1, want in got, bool(got) and want not in got
    if "words" in r or r.get("text"):
        c["judged"] = 1
        # A labelled picture has no other source of text. In a PDF the name may
        # come from stored text, so there the producer decides.
        if good and ("words" in r or any(x["producer"].startswith("ocr:") for x in good[0]["facts"])):
            c["named_by_ocr"] = 1
            # Text invented from noise shares almost nothing with the page.
            c["misleading"] = supported(good[0]["base"], text + " " + " ".join(r.get("headings", []))) < 0.5
    return c


def recognition(r, f, legacy_words=None):
    if "words" not in r:
        return None
    if legacy_words is not None:
        return compare(r["words"], legacy_words)
    w, h = size(f["path"])
    found = [dict(text=t["text"], box=[t["box"][0] * w, t["box"][1] * h, t["box"][2] * w, t["box"][3] * h]) for t in (f.get("reading") or {}).get("regions") or []]
    return compare(r["words"], found)


def publish():
    """Everything the documentation cites, without any text or file name."""
    import platform

    results = ROOT / "results"
    load_json = lambda n: json.loads((results / n).read_text())
    version = lambda *a: subprocess.run(a, env=env(), capture_output=True, text=True)
    first = lambda p: (p.stdout or p.stderr).splitlines()[0]
    present = [p for p in ("legacy", "always", "routed", "adaptive", "both", "tiny", "small") if (OUT / f"held-{p}.jsonl").exists()]
    out = dict(
        version="m4b1-1",
        environment=dict(cpu=next(l.split(": ")[1].strip() for l in open("/proc/cpuinfo") if l.startswith("model name")), logical_cpus=os.cpu_count(), system=platform.platform(),
                         tesseract=first(version("tesseract", "--version")), poppler=first(version("pdftoppm", "-v")), models="tessdata_fast eng+fra; PP-OCRv6 tiny and small on ONNX Runtime 1.32.0"),
        corpus=Counter(f"{r['split']}:{r['group']}" for r in manifest(["tune", "held", "coverage"])),
        held=report("held", ",".join(present))["held"],
        tune=report("tune", "legacy,adaptive,both")["tune"],
        routing=dict(tune=routing("tune"), held=routing("held"), held_with_second_engine=routing("held", "both")),
        unlabelled=dict(adaptive=naming(), with_second_engine=naming(policy="both")),
        rated=dict(adaptive=rated(), with_second_engine=rated("both")),
        performance=dict(start_ms=load_json("start.json"), threads=load_json("threads.json"), workers=load_json("scale.json"), policies=load_json("engines-perf.json"), gpu=load_json("gpu.json")),
    )
    (HERE.parent / "results/m4b-1.json").write_text(json.dumps(out, indent=1, sort_keys=True) + "\n")


def key(r):
    return r.get("alteration") or (r["group"] + ":" + r["kind"] if r["group"] == "pdf" else r["group"])


def family(r):
    """Pools for headline figures: photos, PDFs, altered copies and files as stored."""
    return "all:" + ("altered" if "alteration" in r else "photos" if r["group"].startswith("photo") else "pdfs" if r["group"].startswith("pdf") else "documents" if r["group"] != "damaged" else "damaged")


def report(splits, policies="legacy,always,routed,adaptive"):
    out = {}
    for s in splits.split(","):
        rows = manifest([s])
        for p in policies.split(","):
            found = load(s, p)
            groups, words, times = defaultdict(Counter), defaultdict(Counter), defaultdict(list)
            for r in rows:
                f = found.get(str(ROOT / r["path"]))
                if f is None:
                    continue  # a slow engine that ran on some groups only
                lw = as_before(r["path"]) if p == "legacy" and "words" in r else None
                counts, w = judge(r, f), recognition(r, f, lw)
                for g in (key(r), family(r)):
                    groups[g] += counts
                    times[g].append((f.get("reading") or {}).get("millis", 0) / 1000)
                    if w is not None:
                        words[g] += w
            for g in groups:
                t = sorted(times[g])
                row = {k: v for k, v in groups[g].items() if v}
                if t[-1]:
                    row["seconds"] = dict(median=round(t[len(t) // 2], 3), p95=round(t[min(len(t) - 1, int(len(t) * 0.95))], 3), total=round(sum(t), 1))
                if g in words:
                    row["recognition"] = summary(words[g]) | dict(found=words[g]["found"])
                out.setdefault(s, {}).setdefault(g, {})[p] = row
    return out


def sure(f):
    return (f.get("reading") or {}).get("trusted", 0)


def routing(split, chosen="adaptive"):
    """What screening and retries cost and gain against always reading once."""
    always, routed = load(split, "always"), load(split, chosen)
    out = defaultdict(Counter)
    for r in manifest([split]):
        if "words" not in r:
            continue
        a, b = always[str(ROOT / r["path"])], routed[str(ROOT / r["path"])]
        steps = [s for s in b["reading"].get("steps") or [] if s["action"] in ("read", "retry")]
        legible = sum(len(t) >= 3 for w in r["words"] for t in tokens(w["text"]))
        for c in (out["all"], out["photos" if r["group"].startswith("photo") else "altered" if "alteration" in r else "documents and screens"]):
            c["files"] += 1
            c["with_text"] += legible > 0
            c["read"] += bool(steps)
            c["read_without_text"] += bool(steps) and not legible
            c["skipped_with_text"] += not steps and legible > 0
            # Lost only if reading the skipped picture would have helped.
            c["skipped_that_reading_would_help"] += not steps and sure(a) >= 2
            c["useful_when_always_read"] += sure(a) >= 2
            c["useful"] += sure(b) >= 2
            c["gained"] += sure(b) >= 2 > sure(a)
            c["lost"] += sure(a) >= 2 > sure(b)
            c["retried"] += len(steps) > 1
            c["retry_helped"] += len(steps) > 1 and (steps[-1].get("trusted") or 0) > (steps[0].get("trusted") or 0)
            c["ms_always"] += a["reading"]["millis"]
            c["ms"] += b["reading"]["millis"]
    return out


def naming(split="coverage", policy="adaptive"):
    """Changes to unified names on files without labels. Not a quality score."""
    out = defaultdict(Counter)
    found = load(split, policy)
    for r in manifest([split]):
        f, c = found[str(ROOT / r["path"])], out[r["group"]]
        good = lambda names: [n["base"] for n in names or [] if n["class"] == "informative"]
        before, after = good(f["before"]), good(f["names"])
        c["files"] += 1
        c["read"] += any(s["action"] in ("read", "retry") for s in (f["reading"] or {}).get("steps") or [])
        c["outcome:" + (f["reading"] or {}).get("outcome", "none")] += 1
        c["empty_before"] += not before
        c["filled"] += bool(after and not before)
        c["top_changed"] += bool(before and after and before[0] != after[0])
        c["top_lost"] += bool(before and not after)
        c["evidence_added"] += any(x["producer"].startswith(("ocr:", "pdf-text")) for x in f["facts"] or [])
        c["action:" + f["action"]] += 1
    return out


def rated(policy="adaptive"):
    """Names a person rated in M3b, on the pictures and PDFs read here."""
    import hashlib

    base = ROOT.parent / ".m3"
    get = lambda n: json.loads((base / (n + ".json")).read_text())
    queue, key = get("queue"), get("key")
    answers = json.loads(next((base / queue["version"]).glob("*.json")).read_text())["answers"]
    grades = {}
    for item, k in zip(queue["items"][:30], key["rows"][:30]):
        a = answers.get(item["token"], {})
        if a.get("done") and a.get("decision") == "rated":
            grades[k["id"]] = dict(zip(item["options"], a["grades"]))
    c, found = Counter(), load("coverage", policy)
    for r in manifest(["coverage"]):
        g = grades.get(r["sha256"])
        if g is None:
            continue
        f = found[str(ROOT / r["path"])]
        top = lambda names: names[0]["base"] if names else ""
        a, b = top(f["before"]), top(f["names"])
        c["files"] += 1
        c["informative_before"] += g.get(a) == 4
        c["informative_kept"] += g.get(a) == 4 and a == b
        c["changed"] += a != b
    return c


def table(data):
    for s, groups in data.items():
        for g, ps in groups.items():
            for p, r in ps.items():
                q = r.get("recognition") or {}
                n = r["files"]
                rate = lambda k, d=None: f"{r.get(k, 0)}/{r.get(d, 0) if d else n}"
                print(f"{s[:4]} {g:22} {p:9} f1={q.get('word_f1', 0) or 0:.3f} cer={q.get('cer') or 0:.3f} found={q.get('found', 0):6} ocr={rate('used_ocr'):8} calls={r.get('calls', 0):3} empty={rate('empty'):8} top={rate('title_top', 'titled'):7} any={rate('title_any', 'titled'):7} "
                      f"date={r.get('date_right', 0)}-{r.get('date_wrong', 0)}/{r.get('dates', 0)} ref={r.get('reference_right', 0)}-{r.get('reference_wrong', 0)}/{r.get('references', 0)} mislead={r.get('misleading', 0):3} acc={r.get('accept', 0)} t={r.get('seconds', {}).get('median', 0)}/{r.get('seconds', {}).get('p95', 0)}")


if __name__ == "__main__":
    if sys.argv[1] == "run":
        run(*sys.argv[2:])
    elif sys.argv[1] == "table":
        table(report(*sys.argv[2:]))
    elif sys.argv[1] == "publish":
        publish()
    elif sys.argv[1] in ("routing", "naming", "rated"):
        print(json.dumps(globals()[sys.argv[1]](*sys.argv[2:]), indent=1))
    else:
        print(json.dumps(report(*sys.argv[2:]), indent=1))
