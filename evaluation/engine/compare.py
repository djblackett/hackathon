"""Times two builds of recovername on the same work, best of three.

    python3 -P evaluation/engine/compare.py old new [part of a name]

Needs the folders that the earlier evaluations made. Peak memory is that of the
largest single process. Runs take turns, so that a busy moment hits both.
"""

import json
import os
import shutil
import subprocess
import sys
import tempfile
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
ENV = dict(os.environ, PATH=f"{ROOT}/.m3-ocr/shim:" + os.environ["PATH"], TESSDATA_PREFIX=f"{ROOT}/.m3-ocr/tessdata")
HELD, DOCS, DAMAGED = ".m3-collect/held", ".m3-recover/raw/held", ".m3-recover/office-dev"


def cases(tmp):
    pictures = sorted(str(p) for p in (ROOT / HELD).iterdir() if p.suffix in (".png", ".jpg"))[:120]
    names, relations = tmp / "names.json", tmp / "relations.json"
    files = [dict(id=f"{i:016x}", path=f"/none/{i}.txt", bytes=900, sha256=f"{i:064x}", finding="named", stages=[],
                  proposal=dict(name=f"survey-{i}", level="descriptive", basis="file", confidence="high", review="check", support=[f'title: "Survey {i}", written in the file'], shares=1)) for i in range(50_000)]
    names.write_text(json.dumps(dict(schema="analysis-1", complete=True, files=files)))
    text = dict(id="text-1", same="characters", files=[f["id"] for f in files], words=300, formats=["txt"], strength="proven", evidence={})
    versions = json.loads((ROOT / ".m3-combine/dev-relations.json").read_text())["versions"]
    relations.write_text(json.dumps(dict(schema="relations-1", complete=True, versions=versions, files=[dict(id=f["id"], path=f["path"], bytes=900) for f in files], texts=[text])))
    return {
        "start": lambda p, out, review: [p, "help"],
        "analyse %d healthy documents" % len(list((ROOT / DOCS).iterdir())): lambda p, out, review: [p, "analyze", "--quiet", "--json", "--workers", "8", DOCS],
        "measure 120 pictures": lambda p, out, review: [p, "images", "--json", *pictures],
        "relate 979 files by text, versions and pictures": lambda p, out, review: [p, "relate", "--quiet", "--json", "--text", "--versions", "--pictures", HELD],
        "combine 50,000 equal texts and write the report": lambda p, out, review: [p, "combine", "--quiet", "--verify", "none", "--from", names, "--relations", relations, "--report", out / "combined.json"],
        "export parts of damaged Office files": lambda p, out, review: [p, "recover", "--quiet", "--output", out / "parts", DAMAGED],
        "reopen the review of 979 files": lambda p, out, review: [p, "collections", "list", "--dir", review, "--limit", "5"],
    }


def run(args):
    begin = time.time()
    p = subprocess.run(["/usr/bin/time", "-f", "%M", *map(str, args)], cwd=ROOT, stdout=subprocess.DEVNULL, stderr=subprocess.PIPE, text=True, env=ENV)
    if p.returncode not in (0, 3):
        sys.exit(p.stderr[-1500:])
    return time.time() - begin, int(p.stderr.strip().splitlines()[-1]) / 1024


def main():
    programs = dict(before=Path(sys.argv[1]).resolve(), after=Path(sys.argv[2]).resolve())
    result = {}
    with tempfile.TemporaryDirectory() as t:
        tmp = Path(t)
        for v, p in programs.items():
            run([p, "collections", "scan", "--quiet", "--dir", tmp / v, "--workers", "8", HELD])
        for name, make in cases(tmp).items():
            if len(sys.argv) > 3 and sys.argv[3] not in name:
                continue
            best = {}
            for _ in range(3):
                for v, p in programs.items():
                    out = tmp / "out"
                    out.mkdir()
                    s, mb = run(make(p, out, tmp / v))
                    size = sum(f.stat().st_size for f in out.glob("*.json")) / 1e6
                    shutil.rmtree(out)
                    old = best.get(v, dict(seconds=1e9, peak_mb=1e9))
                    best[v] = dict(seconds=round(min(old["seconds"], s), 2), peak_mb=round(min(old["peak_mb"], mb)), **(dict(report_mb=round(size, 1)) if size else {}))
            result[name] = best
            print(name, best, file=sys.stderr)
    print(json.dumps(result, indent=1))


if __name__ == "__main__":
    main()
