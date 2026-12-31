"""Compares every part that `recover --output` writes with the intact original.

    python3 -P evaluation/recover/export.py pdf|office dev|held PROGRAM

Uses the damaged files that measure.py made for the same half. qpdf reads the
intact PDF files and Python's zipfile the archives, so the truth doesn't come
from the code under test.
"""

import hashlib
import io
import json
import re
import shutil
import subprocess
import sys
import time
import zipfile
import zlib
from collections import Counter
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import corpus as C  # noqa: E402

sha = lambda b: hashlib.sha256(b).hexdigest()  # noqa: E731


def digests(folder):
    return {p.name: sha(p.read_bytes()) for p in folder.iterdir()}


def recover(program, folder, *more):
    began = time.time()
    p = subprocess.run(["/usr/bin/time", "-v", program, "recover", "--json", "--quiet", "--workers", "8", "--kinds", "picture,file,text,component", *more, str(folder)], capture_output=True, timeout=1500)
    peak = re.search(rb"Maximum resident set size \(kbytes\): (\d+)", p.stderr)
    return json.loads(p.stdout), p.returncode, round(time.time() - began, 1), int(peak[1]) // 1024


def main(kind, half, program):
    folder, output = C.WORK / f"{kind}-{half}", C.WORK / f"export-{kind}-{half}"
    if output.exists():
        shutil.rmtree(output)  # made by an earlier run of this script
    origin = {}
    for r in json.loads((C.WORK / f"{kind}-{half}-rows.json").read_text()):
        key = r["record"] if kind == "pdf" else (r["record"], r["kind"])
        origin["f" + sha(f"{key} {r['how']}".encode())[:10]] = (r["record"], r.get("kind", "pdf"), r["how"])
    intact = {(s["record"], s["kind"]): C.path(s) for s in json.loads(C.SOURCES.read_text())}
    before = digests(folder)
    plan, _, plan_time, _ = recover(program, folder)
    assert not output.exists()
    got, status, took, peak = recover(program, folder, "--output", str(output))
    assert digests(folder) == before, "a source file changed"

    counts, odd, entries = Counter(), [], {}
    promised = {s["path"]: [(a["file"], a["bytes"]) for a in s["artifacts"]] for s in plan["sources"]}
    listed = {output / "recover-report.json"}
    todo = []
    for s in got["sources"]:
        name = Path(s["path"]).name
        record, what, how = origin[name]
        assert promised[s["path"]] == [(a["file"], a["bytes"]) for a in s["artifacts"]], "the preview promised something else"
        for l in s.get("left") or []:
            counts["left out: " + l["why"]] += l["count"]
        written = [a for a in s["artifacts"] if a["state"] == "written"]
        if written:
            manifest = output / s["folder"] / "manifest.json"
            listed.add(manifest)
            assert json.loads(manifest.read_text())["source"]["artifacts"] == s["artifacts"]
        for a in s["artifacts"]:
            counts[a["kind"], a["state"]] += 1
            if a["state"] != "written":
                odd.append((name, how, a["file"], a["why"]))
                continue
            p = output / s["folder"] / a["file"]
            listed.add(p)
            b = p.read_bytes()
            assert sha(b) == a["sha256"] and len(b) == a["bytes"]
            if a["kind"] != "text":
                todo.append((intact[record, what], what, how, a, a["sha256"], name))
    assert {p for p in output.rglob("*") if p.is_file()} == listed, "files without a record"

    def compare(x):
        path, what, how, a, digest, name = x
        if what == "pdf":
            number = re.match(r"object (\d+) (\d+)", a["part"])
            true = subprocess.run(["qpdf", "--warning-exit-0", f"--show-object={number[1]},{number[2]}", "--raw-stream-data", str(path)], capture_output=True).stdout
            if "FlateDecode" in a["procedure"]:
                true = zlib.decompress(true)
            return x, sha(true) == digest
        held = inner if a.get("inside") else entries
        return x, digest in held[path].get(re.sub(r" \(\d+\)$", "", a["part"]), ())

    def index(z, into, path):
        for i in z.infolist():
            try:
                b = z.read(i)
            except Exception:
                counts["not readable in the original"] += 1
                continue
            into.setdefault(re.sub(r"[\x00-\x1f\x7f]", "\ufffd", i.filename), set()).add(sha(b))
            if into is entries[path] and b[:4] == b"PK\x03\x04":  # a workbook in a presentation, for example
                with zipfile.ZipFile(io.BytesIO(b)) as within:
                    index(within, inner[path], path)

    inner = {}
    for path in {x[0] for x in todo if x[1] != "pdf"}:
        entries[path], inner[path] = {}, {}
        with zipfile.ZipFile(path) as z:
            index(z, entries[path], path)
    with ThreadPoolExecutor(12) as pool:
        for x, same in pool.map(compare, todo):
            group = "saved again by the evaluation" if x[2].startswith("saved") else "damaged" if x[2] != "intact" else "intact"
            counts[group, "same as in the original" if same else "different"] += 1
            counts["integrity: " + x[3].get("integrity", "?"), "same" if same else "different"] += 1
            if not same:
                odd.append((x[5], x[2], x[3]["part"], x[3]["file"], x[3].get("old", False), x[3].get("limits")))
    result = dict(kind=kind, half=half, files=len(before), searched=got["tally"]["searched"], status=status, seconds=dict(preview=plan_time, export=took), peakMB=peak, bytes=got["tally"]["bytes"], incomplete=got.get("incomplete", []),
                  counts={" / ".join(k) if isinstance(k, tuple) else k: v for k, v in sorted(counts.items(), key=str)})
    (C.WORK / f"export-{kind}-{half}.json").write_text(json.dumps(result, indent=1))
    (C.WORK / f"export-{kind}-{half}-odd.json").write_text(json.dumps(odd, indent=1, ensure_ascii=False))
    print(json.dumps(result, indent=1), len(odd), "odd")


if __name__ == "__main__":
    main(*sys.argv[1:])
