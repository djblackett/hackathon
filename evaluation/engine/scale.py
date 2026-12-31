"""Measures how the shared engine opens and searches a large review folder.

    python3 -P evaluation/engine/scale.py [files]

Writes reports about made-up files into .m3-engine, groups them with the
program, and runs TestMeasureCatalog of internal/engine on them.
"""

import json
import os
import subprocess
import sys
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-engine"


def reports(n):
    ids = [f"{i:016x}" for i in range(n)]
    possible = lambda what: dict(what=what, strength="possible", because=["made up"])
    files = []
    for i, x in enumerate(ids):
        title = f"Survey of the {'northern southern eastern western central'.split()[i % 5]} district number {i // 5}"
        base = title.lower().replace(" ", "-")
        named = dict(name=base, filename=base + ".pdf", level="descriptive", basis="file", confidence="high", review="check", support=[f'title: "{title}", written in the file'], shares=1)
        stages = [dict(stage="open", did="ran", why="every file is read once", millis=3), dict(stage="read", did="skipped", why="the stored text is enough")]
        files.append(dict(id=x, path=f"/recovered/{i // 1000:03d}/f{i:06d}.pdf", bytes=1000 + i % 977, sha256=f"{i // 3 if i % 2 else i + n:064x}", extension=".pdf", format="application/pdf", finding="informative", proposal=named if i % 3 else dict(level="unidentified", review="none", shares=0), stages=stages))
    families = [dict(id=f"versions-{i}", files=ids[i:i + 5], order="none", ordered=0, pairs=0, reading=possible("versions")) for i in range(0, n // 2, 5)]
    return dict(schema="analysis-1", complete=True, files=files), dict(schema="relations-1", complete=True, versions=dict(rules="relate-1"), files=[dict(id=f["id"], path=f["path"], bytes=f["bytes"]) for f in files], families=families)


def main():
    n = int(sys.argv[1]) if len(sys.argv) > 1 else 100_000
    folder = WORK / f"review-{n}"
    folder.mkdir(parents=True, exist_ok=True)
    names, relations = reports(n)
    (folder / "names.json").write_text(json.dumps(names))
    (folder / "relations.json").write_text(json.dumps(relations))
    program = WORK / "recovername"
    subprocess.run(["go", "build", "-o", program, "./cmd/recovername"], cwd=ROOT, check=True)
    p = subprocess.run([program, "collections", "build", "--dir", folder, "--quiet", "--verify", "none"], capture_output=True, text=True)
    if p.returncode not in (0, 3):
        sys.exit(p.stderr)
    p = subprocess.run(["go", "test", "-count=1", "-run", "TestMeasureCatalog", "-v", "./internal/engine"], cwd=ROOT, capture_output=True, text=True, env=dict(os.environ, ENGINE_SCALE=str(folder)))
    if p.returncode:
        sys.exit(p.stdout)
    result = json.loads(p.stdout[p.stdout.index("{"):p.stdout.rindex("}") + 1])
    result["reports_mb"] = round(sum(f.stat().st_size for f in folder.glob("*.json")) / 1e6, 1)
    print(json.dumps(result, indent=1, sort_keys=True))


if __name__ == "__main__":
    main()
