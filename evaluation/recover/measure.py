"""Damages intact documents in known ways and measures what is recovered.

    python3 -P evaluation/recover/measure.py pdf dev|held PROGRAM

Every damaged file is judged against its own intact original, which the program
never sees. Poppler reads the originals, so the truth doesn't come from the code
under test. Rules must be committed before `held` is run.
"""

import hashlib
import json
import os
import random
import re
import shutil
import statistics
import subprocess
import sys
import time
import unicodedata
import zlib
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import corpus as C  # noqa: E402

WORK = C.WORK
TITLES = json.loads(C.TITLES.read_text())
SMALL = set("the of and to in is for with that on are by be as at from an or a de la le les des du et en un une el los las y para por con der die das und von im zu mit do da dos das e em no na il di che per".split())


def words(s):
    s = unicodedata.normalize("NFKC", s).lower().replace("\u00ad", "")
    s = "".join(c for c in unicodedata.normalize("NFD", s) if not unicodedata.combining(c))
    return re.findall(r"[^\W_]+", s)


def telling(s):
    return [w for w in words(s) if w not in SMALL]


def upper(k, n, z=1.96):
    """The upper end of the 95 % Wilson interval."""
    if not n:
        return 1.0
    p = k / n
    return min(1.0, (p + z * z / (2 * n) + z * ((p * (1 - p) + z * z / (4 * n)) / n) ** .5) / (1 + z * z / n))


def lower(k, n):
    return 1 - upper(n - k, n)


def judge(name, truth):
    """Says how a name relates to the intact document.

    title       it shares most of its telling words with the published title
    page 1      its words stand together on the first page
    document    they stand together on a later page
    stored      it is the title stored in the document, which the text doesn't show
    wrong       none of these, so the document contradicts it
    """
    mine = telling(name)
    if not mine:
        return "wrong"
    title = telling(truth["title"])
    shared = len(set(mine) & set(title))
    if title and shared >= 2 and (shared * 10 >= 6 * len(set(mine)) or shared * 10 >= 6 * len(set(title))):
        return "title"
    # Names cut words at a limit, and lines break words.
    tight = "".join(words(name))
    for where in ("page 1", "document"):
        if tight in truth["tight"][where]:
            return where
        have = set(truth["words"][where])
        if len(set(mine)) >= 2 and sum(w in have for w in set(mine)) * 10 >= 9 * len(set(mine)):
            return where
    if truth["stored"] and "".join(words(truth["stored"])).startswith(tight[:40]):
        return "stored"
    return "wrong"


def verdict(how, name, truth):
    if not name:
        return ""
    if how.startswith("saved again"):
        return "title" if words(name) == words(REVISED) else "historical" if judge(name, truth) in ("title", "page 1", "stored") else judge(name, truth)
    return judge(name, truth)


def run(*a, data=None):
    return subprocess.run(a, input=data, capture_output=True, timeout=120).stdout.decode("utf-8", "replace")


def truth_of(s):
    title = TITLES[str(s["record"])]
    p = str(C.path(s))
    first, full = run("pdftotext", "-q", "-l", "1", p, "-"), run("pdftotext", "-q", p, "-")
    info = dict(l.split(":", 1) for l in run("pdfinfo", p).splitlines() if ":" in l)
    return dict(title=title, stored=info.get("Title", "").strip(), encrypted=info.get("Encrypted", "").strip().startswith("yes"), pages=int(info.get("Pages", "0").strip() or 0),
                readable=sum(c.isalpha() for c in full) > 200, words={"page 1": words(first), "document": words(full)}, tight={"page 1": "".join(words(first)), "document": "".join(words(full))})


def damages(b, r):
    n = len(b)
    yield "cut 50-80 %", b[:int(n * r.uniform(.5, .8))]
    yield "cut 90 %", b[:n * 9 // 10]
    at = max(b.rfind(b"\nxref"), b.rfind(b" obj", 0, max(0, b.rfind(b"/XRef"))) - 8)
    if at > n // 2:
        yield "no index", b[:at]
        yield "index zeroed", b[:at] + bytes(n - at)
    yield "no beginning", b[n // 20:]
    size = max(512, n // 20)
    at = int(n * r.uniform(.2, .6))
    yield "hole", b[:at] + bytes(size) + b[at + size:]


REVISED = "Notice of the Replacement Edition"


def saved_again(b, source):
    """Appends a later version of page 1, as programs do when they save changes.

    The text that page 1 had before is then historical. In the second file the
    later version breaks off, so it can't be read, but it shows that the earlier
    one was replaced.
    """
    m = re.search(r"page 1: (\d+) 0 R", run("qpdf", "--show-pages", str(source)))
    if not m:
        return
    text = f"BT /F1 24 Tf 60 700 Td ({REVISED}) Tj ET BT /F1 11 Tf 60 650 Td (This edition replaces the one that was published before and is the only one in force.) Tj ET"
    free = max(map(int, re.findall(rb"[\r\n ](\d{1,7}) 0 obj", b)), default=0) + 100_000
    head = f"\n{free} 0 obj\n<</Length {len(text)}>>\nstream\n{text}\nendstream\nendobj\n{m[1]} 0 obj\n<</Type/Page/MediaBox[0 0 600 800]/Contents {free} 0 R/Resources<</Font<</F1 <</Type/Font/Subtype/Type1/BaseFont/Helvetica/Encoding/WinAnsiEncoding>>".encode()
    yield "saved again, no index", b + head + b">>>>>>\nendobj\n"
    yield "saved again, cut", b + head


def analyze(program, folder, *more):
    began = time.time()
    out = subprocess.run(["/usr/bin/time", "-v", program, "analyze", "--json", "--evidence", "--quiet", "--workers", "8", *more, str(folder)], capture_output=True, timeout=1500)
    peak = re.search(rb"Maximum resident set size \(kbytes\): (\d+)", out.stderr)
    return {os.path.basename(f["path"]): f for f in json.loads(out.stdout)["files"]}, time.time() - began, int(peak[1]) // 1024 if peak else 0


def digests(folder):
    return {p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in folder.iterdir()}


def pdf(half, program):
    sources = [s for s in json.loads(C.SOURCES.read_text()) if s["kind"] == "pdf" and s["half"] == half and C.path(s).exists()]
    folder = WORK / f"pdf-{half}"
    shutil.rmtree(folder, ignore_errors=True)
    folder.mkdir(parents=True)
    with ThreadPoolExecutor(12) as pool:
        truths = dict(zip((s["record"] for s in sources), pool.map(truth_of, sources)))
    made = {}
    for s in sources:
        b, r = C.path(s).read_bytes(), random.Random(f"damage {s['record']}")
        for how, d in [("intact", b), *damages(b, r), *([] if truths[s["record"]]["encrypted"] else saved_again(b, C.path(s)))]:
            name = "f" + hashlib.sha256(f"{s['record']} {how}".encode()).hexdigest()[:10]
            (folder / name).write_bytes(d)
            made[name] = (s["record"], how)
    before = digests(folder)
    plain, plain_time, _ = analyze(program, folder)
    got, took, peak = analyze(program, folder, "--recover-damaged")
    assert digests(folder) == before, "a source file changed"

    rows = []
    for name, (record, how) in made.items():
        t, f, old = truths[record], got[name], plain[name]
        x = (f.get("evidence") or {}).get("recovered") or {}
        lines = [l for l in x.get("text") or [] if not l.get("old") and l.get("role") != "title"]
        vocabulary = set(t["words"]["document"])
        long = [w for l in lines for w in words(l["text"]) if len(w) > 3 and w.isalpha()]
        rows.append(dict(record=record, how=how, name=f["proposal"].get("name", ""), before=old["proposal"].get("name", ""), review=f["proposal"]["review"], verdict=verdict(how, f["proposal"].get("name", ""), t),
                         recovered=bool(x) and x["outcome"] == "found", outcome=x.get("outcome", ""), lines=len(lines), words=len(long), known=sum(w in vocabulary or w in t["tight"]["document"] for w in long),
                         assumed=sum(l["letters"] == "assumed" for l in lines), encrypted=t["encrypted"], readable=t["readable"],
                         ms=next((z.get("millis", 0) for z in f["stages"] if z["stage"] == "recover"), 0), from_parts=any("single part" in z for z in f["proposal"].get("support", []))))
    (WORK / f"pdf-{half}-rows.json").write_text(json.dumps(rows, indent=1, ensure_ascii=False))
    changed = [r for r in rows if r["how"] == "intact" and r["name"] != r["before"]]
    result = dict(half=half, sources=len(sources), files=len(rows), seconds=dict(plain=round(plain_time, 1), recovery=round(took, 1)), peakMB=peak, intactNamesChanged=len(changed), byDamage={})
    for how in dict.fromkeys(r["how"] for r in rows):
        g = [r for r in rows if r["how"] == how]
        unnamed = [r for r in g if not r["before"]]
        named = [r for r in unnamed if r["name"]]
        v = Counter(r["verdict"] for r in named)
        result["byDamage"][how] = dict(files=len(g), namedBefore=len(g) - len(unnamed), unnamed=len(unnamed), withText=sum(r["lines"] > 0 for r in unnamed), named=len(named), verdicts=dict(v))
    cuts = [r for r in rows if r["how"].startswith("cut") and not r["before"]]
    named = [r for r in cuts if r["name"]]
    bad = [r for r in rows if r["how"] != "intact" and not r["how"].startswith("saved") and r["name"] and not r["before"]]
    wrong = [r for r in bad if r["verdict"] == "wrong"]
    checked = [r for r in rows if r["words"] >= 20 and r["readable"] and not r["how"].startswith("saved")]  # those hold words of their own
    result |= dict(cutUnnamed=len(cuts), cutNamed=len(named), cutShare=round(len(named) / max(1, len(cuts)), 3), cutShareAtLeast=round(lower(len(named), len(cuts)), 3),
                   namedDamaged=len(bad), wrong=len(wrong), wrongSources=len({r["record"] for r in wrong}), wrongAtMost=round(upper(len(wrong), len(bad)), 3),
                   wordsRead=sum(r["words"] for r in checked), wordsKnown=sum(r["known"] for r in checked), filesUnder95=sum(r["known"] < .95 * r["words"] for r in checked), filesJudged=len(checked),
                   historical=sum(r["verdict"] == "historical" for r in rows), notForReview=sum(r["from_parts"] and r["review"] != "check" for r in rows), medianMS=statistics.median([r["ms"] for r in rows if r["ms"]] or [0]), maxMS=max(r["ms"] for r in rows))
    (WORK / f"pdf-{half}.json").write_text(json.dumps(result, indent=1))
    print(json.dumps(result, indent=1))
    return rows


def pictures(half, program):
    """Decodes every JPEG that is called whole with a second program. Needs Pillow."""
    import io

    from PIL import Image
    folder = WORK / f"pdf-{half}"
    got, _, _ = analyze(program, folder, "--recover-damaged")
    counts, same = Counter(), 0
    for name, f in sorted(got.items()):
        b = (folder / name).read_bytes()
        for p in ((f.get("evidence") or {}).get("recovered") or {}).get("parts") or []:
            if p["kind"] != "picture":
                continue
            counts[p.get("format", ""), "whole" if p["whole"] else "not whole"] += 1
            if p.get("format") == "jpeg" and p["whole"]:
                try:
                    data = b[p["from"]:p["to"]]
                    if p.get("method", "").startswith("FlateDecode"):
                        data = zlib.decompressobj().decompress(data)
                    Image.open(io.BytesIO(data)).load()
                    same += 1
                except Exception as e:
                    print(name, p["id"], e)
    print(json.dumps({"parts": {" ".join(k).strip(): v for k, v in counts.items()}, "jpegDecoded": same}, indent=1))


if __name__ == "__main__":
    dict(pdf=pdf, pictures=pictures)[sys.argv[1]](*sys.argv[2:])
