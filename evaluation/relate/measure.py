"""Measures M6a. Everything runs on this computer and only reads the inputs.

    python3 -P evaluation/relate/measure.py controlled        # files with a known truth
    python3 -P evaluation/relate/measure.py scale             # made-up signatures
    .m3-ocr/venv/bin/python -P evaluation/relate/measure.py real   # recordings of earlier milestones
    python3 -P evaluation/relate/measure.py publish           # evaluation/results/m6a.json

"real" compares the program with a second implementation in this file, which
shares no code with it: hashlib, zipfile, tarfile and PDFium.
"""

import hashlib
import io
import itertools
import json
import os
import random
import subprocess
import sys
import tarfile
import tempfile
import time
import zipfile
from collections import Counter, defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-relate"
REAL = [".m3", ".m3-fusion/files", ".m3-images", ".m3-ocr/files", ".m3-vlm/files", "testdata", "files/input"]


def build():
    WORK.mkdir(exist_ok=True)
    for name, package in (("recovername", "./cmd/recovername"), ("corpus", "./evaluation/relate/corpus"), ("bench", "./evaluation/relate/bench")):
        subprocess.run(["go", "build", "-o", str(WORK / name), package], cwd=ROOT, check=True)


def relate(*args, cwd=ROOT):
    p = subprocess.run([str(WORK / "recovername"), "relate", "--quiet", "--json", *args], cwd=cwd, capture_output=True, text=True)
    if p.returncode not in (0, 3):
        raise SystemExit(p.stderr[-500:])
    return json.loads(p.stdout)


def sha(b):
    return hashlib.sha256(b).hexdigest()


def tree(folder):
    return {str(p.relative_to(folder)): (p.stat().st_mtime_ns, p.stat().st_mode, sha(p.read_bytes())) for p in sorted(Path(folder).rglob("*")) if p.is_file()}


def rate(got, want):
    """Precision and recall of two sets."""
    hit = len(got & want)
    return dict(expected=len(want), found=len(got), correct=hit, false=len(got - want), missed=len(want - got),
                precision=round(hit / len(got), 4) if got else None, recall=round(hit / len(want), 4) if want else None)


def controlled():
    with tempfile.TemporaryDirectory() as t:
        folder = Path(t) / "corpus"
        subprocess.run([str(WORK / "corpus"), str(folder)], check=True)
        truth, files = json.loads((folder / "truth.json").read_text()), folder / "files"
        before = tree(files)
        r = relate("--inspect", "files", cwd=folder)
        content = {name: v[2] for name, v in before.items()}
        path = {f["id"]: f["path"].removeprefix("files/") for f in r["files"]}
        c = lambda i: content[path[i]]
        out = dict(files=len(before), complete=r["complete"])

        groups = {frozenset(path[i] for i in g["files"]) for g in r["copies"]}
        out["copies"] = dict(groups=rate(groups, {frozenset(g) for g in truth["copies"]}),
                             pairs=rate({frozenset(p) for g in groups for p in itertools.combinations(g, 2)}, {frozenset(p) for g in truth["copies"] for p in itertools.combinations(g, 2)}))
        key = lambda x, name: (name(x["from"]), x["type"], name(x["to"]) if x.get("to") else "", x["strength"])
        got = {key(x, c) for x in r["relations"]}
        want = {key(x, content.get) for x in truth["relations"]}
        kinds = sorted({(x[1], x[3]) for x in got | want})
        out["relations"] = {f"{k} {s}": rate({x for x in got if (x[1], x[3]) == (k, s)}, {x for x in want if (x[1], x[3]) == (k, s)}) for k, s in kinds}
        out["proven"] = rate({x for x in got if x[3] == "proven"}, {x for x in want if x[3] == "proven"})
        out["shared"] = rate({frozenset(path[w["file"]] for w in s["in"]) for s in r.get("shared", [])}, {frozenset(s) for s in truth["shared"]})
        out["empty"] = rate({path[i] for i in r.get("empty", [])}, set(truth["empty"]))
        out["partly"] = rate({(path[g["file"]], g["outcome"]) for g in r.get("partly", [])}, set(truth["partly"].items()))
        found = {frozenset((x[0], x[2])) for x in got} | {frozenset(content[p] for p in g) for g in groups}
        out["traps"] = dict(pairs=len(truth["traps"]), related=sum(frozenset(content[p] for p in t) in found for t in truth["traps"]))
        out["documented_misses"] = dict(relations=len(truth["beyond"]), found=len(got & {key(x, content.get) for x in truth["beyond"]}))
        evidence = [e for x in r["relations"] for e in x["evidence"]]
        out["provenance"] = dict(relations=len(r["relations"]), with_evidence=sum(bool(x["evidence"]) for x in r["relations"]), evidence=len(evidence),
                                 complete=sum(all(e.get(k) for k in ("what", "origin", "at", "by")) for e in evidence))
        out["private_ids_in_report"] = sum(s in json.dumps(r) for s in ("xmp.did", "xmp.iid"))

        plain = lambda r: json.dumps({k: v for k, v in r.items() if k != "millis"})
        names = sorted(os.listdir(files))
        orders = [names, names[::-1], random.Random(1).sample(names, len(names))]
        runs = [relate("--inspect", "--workers", str(w), *(f"files/{n}" for n in o), cwd=folder) for w, o in zip((1, 4, 16), orders)]
        out["same_with_any_order_and_workers"] = all(plain(x) == plain(r) for x in runs)
        out["inputs_unchanged"] = tree(files) == before
    return out


OFFICE = {"word/document.xml": "o", "xl/workbook.xml": "o", "ppt/presentation.xml": "o"}


def members(b, level=0):
    """Components of a container, by the same definitions as in docs/m6a.md."""
    out = []
    if b[:4] in (b"PK\x03\x04", b"PK\x05\x06"):
        z = zipfile.ZipFile(io.BytesIO(b))
        names = [i.filename.lower() for i in z.infolist()]
        office = any(n in OFFICE for n in names)
        odf = "mimetype" in names and z.read("mimetype").startswith(b"application/vnd.oasis.opendocument")
        epub = "mimetype" in names and z.read("mimetype").strip() == b"application/epub+zip"
        for i in z.infolist():
            n = i.filename.lower()
            if i.is_dir() or office and not ("/media/" in n or "/embeddings/" in n or n.startswith("docprops/thumbnail.")):
                continue
            if odf and not n.startswith(("pictures/", "media/", "thumbnails/")) or epub and (n == "mimetype" or n.startswith("meta-inf/")):
                continue
            try:
                out.append(z.read(i))
            except (zipfile.BadZipFile, NotImplementedError, RuntimeError, OSError, ValueError):
                pass
            except Exception as e:  # zlib.error
                if type(e).__name__ != "error":
                    raise
    elif b[:3] == b"\x1f\x8b\x08" or b[257:262] == b"ustar":
        import gzip

        plain = gzip.decompress(b) if b[:2] == b"\x1f\x8b" else b
        if plain[257:262] == b"ustar":
            with tarfile.open(fileobj=io.BytesIO(plain)) as t:
                out += [t.extractfile(m).read() for m in t if m.isfile()]
        else:
            out.append(plain)
    elif b[:5] == b"%PDF-":
        out += pdf(b)
    if level == 0:
        for x in list(out):
            try:
                out += members(x, 1)
            except Exception:
                pass
    return out


def pdf(b):
    """JPEG and JPEG 2000 files in a PDF, as PDFium sees them on its pages."""
    import ctypes

    import pypdfium2.raw as c

    doc = c.FPDF_LoadMemDocument(b, len(b), None)
    out = []
    if not doc:
        return out
    for n in range(c.FPDF_GetPageCount(doc)):
        page = c.FPDF_LoadPage(doc, n)
        if not page:
            continue
        for k in range(c.FPDFPage_CountObjects(page)):
            o = c.FPDFPage_GetObject(page, k)
            if c.FPDFPageObj_GetType(o) != c.FPDF_PAGEOBJ_IMAGE:
                continue
            filters = []
            for f in range(c.FPDFImageObj_GetImageFilterCount(o)):
                name = ctypes.create_string_buffer(64)
                c.FPDFImageObj_GetImageFilter(o, f, name, 64)
                filters.append(name.value.decode())
            if filters not in (["DCTDecode"], ["JPXDecode"]):
                continue
            size = c.FPDFImageObj_GetImageDataRaw(o, None, 0)
            data = ctypes.create_string_buffer(size)
            c.FPDFImageObj_GetImageDataRaw(o, data, size)
            out.append(data.raw)
        c.FPDF_ClosePage(page)
    c.FPDF_CloseDocument(doc)
    return out


def real():
    import pypdfium2  # noqa: F401 - missing, it would look like 151 PDFs without pictures

    roots = [r for r in REAL if (ROOT / r).exists()]
    begin = time.time()
    r = relate("--inspect", "--digests", "--workers", "8", *roots)
    out = dict(seconds=round(time.time() - begin, 1), complete=r["complete"], summary=r["summary"])
    paths = [Path(d) / f for root in roots for d, _, fs in os.walk(ROOT / root) for f in fs]
    paths = [p for p in paths if p.is_file() and not p.is_symlink()]
    out["megabytes"] = round(sum(p.stat().st_size for p in paths) / 1e6)

    def one(p):
        b = p.read_bytes()
        return str(p.relative_to(ROOT)), sha(b), len(b)

    by, first, links = defaultdict(set), {}, defaultdict(set)
    with ThreadPoolExecutor(8) as pool:
        for name, h, n in pool.map(one, paths):
            if n:
                by[h].add(name)
    for name in (n for names in by.values() for n in names):
        s = os.stat(ROOT / name)
        links[s.st_dev, s.st_ino].add(name)
    path = {f["id"]: f["path"] for f in r["files"]}
    out["copies"] = rate({frozenset(path[i] for i in g["files"]) for g in r["copies"]}, {frozenset(x) for x in by.values() if len(x) > 1})
    out["linked"] = rate({frozenset(path[i] for i in x) for g in r["copies"] for x in g.get("linked", [])}, {frozenset(x) for x in links.values() if len(x) > 1})
    content = {n: h for h, names in by.items() for n in names}
    want, containers, whole = set(), Counter(), {}
    for h, names in by.items():
        b = (ROOT / min(names)).read_bytes()
        try:
            parts = {sha(x): x for x in members(b) if x}
            inside = set(parts)
            if parts:
                whole[h] = b, parts
        except Exception as e:
            containers[f"not compared: {type(e).__name__}"] += 1
            continue
        kind = "pdf" if b[:5] == b"%PDF-" else "zip" if b[:2] == b"PK" else "other"
        containers[f"{kind} read"] += kind != "other" or bool(inside)
        containers[f"{kind} with components"] += bool(inside)
        want |= {(h, x) for x in inside if x in by and x != h}
    got, thumbs = set(), 0
    for x in r["relations"]:
        if x["type"] == "holds":
            if x["evidence"][0]["at"] == "EXIF thumbnail":
                thumbs += 1  # not covered by the second implementation
                continue
            got.add((content[path[x["from"]]], content[path[x["to"]]]))
    out["holds"] = rate(got, want)
    out["holds"]["exif_thumbnails_not_compared"] = thumbs
    # A relation that only one side found is checked on its own: do the bytes
    # of the file occur in the container as they are?
    odd = [(a, b) for a, b in got - want]
    out["holds"]["false_but_bytes_occur"] = sum((ROOT / min(by[b])).read_bytes() in (ROOT / min(by[a])).read_bytes() for a, b in odd)
    out["containers"] = dict(containers)
    out["every_component"] = every_component(whole)
    out["other_relations"] = {k: v for k, v in r["summary"].get("relations", {}).items() if k != "holds"}
    # The cheap run, which reads only files that share their size.
    begin = time.time()
    cheap = relate("--workers", "8", *roots)
    out["without_inspect"] = dict(seconds=round(time.time() - begin, 1), hashed=cheap["hashed"], same_groups=[g["files"][0:0] or len(g["files"]) for g in cheap["copies"]] == [len(g["files"]) for g in r["copies"]])
    return out


def every_component(whole):
    """Few components also exist as files. Here each one does, for a while."""
    with tempfile.TemporaryDirectory(dir=WORK) as t:
        want, kind = set(), {}
        for h, (b, parts) in whole.items():
            (Path(t) / h).write_bytes(b)
            kind[h] = "pdf" if b[:5] == b"%PDF-" else "zip" if b[:2] == b"PK" else "other"
            for x, data in parts.items():
                (Path(t) / x).write_bytes(data)
                want.add((h, x))
        r = relate("--inspect", "--workers", "8", t)
        name = {f["id"]: Path(f["path"]).name for f in r["files"]}
        first = {i: min(name[k] for k in g["files"]) for g in r["copies"] for i in g["files"]}
        got = {(first.get(x["from"], name[x["from"]]), first.get(x["to"], name[x["to"]])) for x in r["relations"] if x["type"] == "holds"}
        got = {(a, b) for a, b in got if a in whole}
        out = {k: rate({x for x in got if kind[x[0]] == k}, {x for x in want if kind[x[0]] == k}) for k in sorted(set(kind.values()))}
        names = {k: Counter() for k in ("missed", "only_relate")}
        for x in want - got:
            names["missed"][kind[x[0]]] += 1
        odd = {(name[x["from"]], name[x["to"]]): x["evidence"][0]["at"] for x in r["relations"] if x["type"] == "holds"}
        for x in got - want:
            names["only_relate"][f"{kind[x[0]]}: {Path(odd[x]).suffix or odd[x].split()[0]}"] += 1
        out["difference"] = {k: dict(v) for k, v in names.items()}
    return out


def scale():
    out = []
    for w in ("mostly-unique", "small-groups", "huge-groups", "repeated-ids", "embedded", "mixed"):
        for n in (1000, 10000, 100000):
            runs = [json.loads(subprocess.run([str(WORK / "bench"), w, str(n)], capture_output=True, text=True, check=True).stdout) for _ in range(3)]
            out.append(sorted(runs, key=lambda r: r["relate_ms"])[1])
            print(out[-1])
    return out


def reading():
    """The cost of files as opposed to signatures: 20,000 small ones."""
    with tempfile.TemporaryDirectory(dir=WORK) as t:
        rng = random.Random(6)
        for i in range(20000):
            d = Path(t) / str(i // 500)
            d.mkdir(exist_ok=True)
            (d / f"f{i}").write_bytes(rng.randbytes(20000) if i % 5 else b"copy" * 5000)
        out = dict(files=20000, bytes_each=20000)
        for name, args in (("without_inspect", []), ("inspect", ["--inspect"])):
            begin = time.time()
            r = relate("--workers", "8", *args, t)
            out[name] = dict(seconds=round(time.time() - begin, 1), hashed=r["hashed"], groups=r["summary"]["groups"])
    return out


def main(step):
    if step == "publish":
        parts = {n: json.loads((WORK / f"{n}.json").read_text()) for n in ("controlled", "real", "scale", "reading", "naming") if (WORK / f"{n}.json").exists()}
        (ROOT / "evaluation/results/m6a.json").write_text(json.dumps(dict(schema="m6a-1", **parts), indent=1) + "\n")
        return
    build()
    out = {"controlled": controlled, "real": real, "scale": scale, "reading": reading}[step]()
    (WORK / f"{step}.json").write_text(json.dumps(out, indent=1))
    print(json.dumps(out, indent=1))


if __name__ == "__main__":
    main(sys.argv[1])
