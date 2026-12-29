"""Asks whether an ordinary later edit can pass for the file a cut-off copy came from.

    python3 -P evaluation/relate/edits.py [program]

Real pictures are saved, retouched near the bottom and saved again with the same
settings. PDFs get an incremental update, Word files a changed last entry. Only
the edit is kept, beside the first half of the unedited file. Every reading that
names the edit as the counterpart is one that the bytes cannot tell from a right
one. The pictures were seen before, so this is a counterexample and no
validation. Needs Pillow and pypdf. Only counts are written.
"""

import hashlib
import io
import json
import shutil
import subprocess
import sys
import zipfile
from collections import Counter, defaultdict
from pathlib import Path

from PIL import Image, ImageDraw
from pypdf import PdfWriter

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-text" / "edits"
MOST = 150


def picture(b, form):
    with Image.open(io.BytesIO(b)) as m:
        m = m.convert("RGB")
        if m.width * m.height > 4_000_000 or min(m.size) < 200:
            return None
        later = m.copy()
        w, h = m.size
        ImageDraw.Draw(later).rectangle([w // 4, h * 9 // 10, w // 2, h * 19 // 20], fill=(200, 30, 30))
    out = []
    for x in (m, later):
        f = io.BytesIO()
        x.save(f, form, **({"quality": 85} if form == "JPEG" else {}))
        out.append(f.getvalue())
    return out


def pdf(b):
    w = PdfWriter(io.BytesIO(b), incremental=True)
    w.add_metadata({"/Subject": "edited"})
    f = io.BytesIO()
    w.write(f)
    return [b, f.getvalue()]


def word(b):
    src = zipfile.ZipFile(io.BytesIO(b))
    names = src.namelist()
    # A program that writes the text last and leaves pictures and styles alone.
    names.sort(key=lambda n: n == "word/document.xml")
    out = []
    for edit in (b"", b"<!-- edited -->"):
        f = io.BytesIO()
        with zipfile.ZipFile(f, "w", zipfile.ZIP_DEFLATED) as z:
            for n in names:
                z.writestr(zipfile.ZipInfo(n, (2026, 1, 1, 0, 0, 0)), src.read(n) + (edit if n == "word/document.xml" else b""), zipfile.ZIP_DEFLATED)
        out.append(f.getvalue())
    return out


def sources():
    seen = set()
    for root in (".m3-images", ".m3-fusion/files", ".m3"):
        for p in sorted((ROOT / root).rglob("*")):
            if p.is_file() and not p.is_symlink() and 8192 < p.stat().st_size < 8 << 20:
                b = p.read_bytes()
                h = hashlib.sha256(b).hexdigest()
                if h not in seen:
                    seen.add(h)
                    yield h, b


def main(program):
    shutil.rmtree(WORK, ignore_errors=True)
    WORK.mkdir(parents=True)
    made = Counter()
    for h, b in sources():
        kinds = []
        if b[:3] == b"\xff\xd8\xff" or b[:4] == b"\x89PNG":
            kinds = [("jpeg", lambda: picture(b, "JPEG")), ("png", lambda: picture(b, "PNG"))]
        elif b[:5] == b"%PDF-":
            kinds = [("pdf", lambda: pdf(b))]
        elif b[:4] == b"PK\x03\x04" and b"word/" in b:
            kinds = [("docx", lambda: word(b))]
        for kind, make in kinds:
            if made[kind] >= MOST:
                continue
            try:
                pair = make()
            except Exception:
                continue
            if not pair or pair[0] == pair[1]:
                continue
            made[kind] += 1
            d = WORK / f"{kind}-{h[:12]}"
            d.mkdir()
            (d / "cut").write_bytes(pair[0][:len(pair[0]) // 2])
            (d / "later").write_bytes(pair[1])
    p = subprocess.run([program, "relate", "--quiet", "--json", "--damaged", str(WORK)], capture_output=True, text=True)
    r = json.loads(p.stdout)
    path = {f["id"]: Path(f["path"]) for f in r["files"]}
    got = defaultdict(Counter)
    for x in r["relations"]:
        if x["type"] not in ("prefix-of", "padded-prefix-of") or not x.get("to"):
            continue
        a, b = path[x["from"]], path[x["to"]]
        if a.parent == b.parent and a.name == "cut":
            got[a.parent.name.split("-")[0]][x["reading"]["strength"] if x.get("reading") else "fact only"] += 1
    out = {k: dict(made=made[k], edit_named_as_counterpart=dict(got[k])) for k in sorted(made)}
    print(json.dumps(out, indent=1))
    shutil.rmtree(WORK)
    return out


if __name__ == "__main__":
    main(str(Path(sys.argv[1] if len(sys.argv) > 1 else ROOT / ".m3-relate" / "recovername").resolve()))
