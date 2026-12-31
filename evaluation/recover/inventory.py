"""M7.0: what survives in damaged files, and what the program makes of them now.

    .m3-vision/venv/bin/python -P evaluation/recover/inventory.py PROGRAM

Takes a few intact files of each format from earlier corpora, damages each in
seven ways, and counts for each result: does an ordinary parser open it, does
`analyze` propose a name, and which components are still whole. The components
are found by independent code here and not by the program under test.
"""

import io
import json
import os
import random
import re
import shutil
import struct
import subprocess
import sys
import zipfile
import zlib
from collections import Counter, defaultdict
from pathlib import Path

from PIL import Image

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-recover"
FROM = [".m3-collect/dev", ".m3-collect/held", ".m3-combine/dev", ".m3-fusion/files", ".m3-relate/linked-dev-e42fab3d94", "files/input"]
EACH = 6


def kind(b):
    if b[:5] == b"%PDF-":
        return "pdf"
    if b[:4] == b"PK\3\4":
        try:
            z = zipfile.ZipFile(io.BytesIO(b))
        except Exception:
            return None
        names = set(z.namelist())
        for mark, k in {"word/document.xml": "docx", "xl/workbook.xml": "xlsx", "ppt/presentation.xml": "pptx"}.items():
            if mark in names:
                return k
        return {b"application/vnd.oasis.opendocument.text": "odt"}.get(z.read("mimetype")) if "mimetype" in names else "zip"
    if b[:4] in (b"II*\0", b"MM\0*"):
        return "tiff"
    if b[:3] == b"\xff\xd8\xff":
        return "jpeg"
    if b[:4] == b"\x89PNG":
        return "png"
    if b[:4] == b"RIFF" and b[8:12] == b"WEBP":
        return "webp"
    if b[4:8] == b"ftyp":
        return "mp4"


def sources():
    out = defaultdict(list)
    for folder in FROM:
        for p in sorted((ROOT / folder).rglob("*")):
            if p.is_file() and 6_000 < p.stat().st_size < 4_000_000:
                with p.open("rb") as f:
                    head = f.read(12)
                if head[:4] not in (b"%PDF", b"PK\3\4", b"II*\0", b"MM\0*", b"\x89PNG", b"RIFF") and head[:3] != b"\xff\xd8\xff" and head[4:8] != b"ftyp":
                    continue
                b = p.read_bytes()
                k = kind(b)
                if k and len(out[k]) < EACH and not (k == "pdf" and b"%%EOF" not in b[-2048:]):
                    out[k].append(b)
    # Formats that the earlier corpora lack are made here.
    if len(out["mp4"]) < 2 and shutil.which("ffmpeg"):
        for i, flags in enumerate(([], ["-movflags", "+faststart"])):
            p = WORK / f"made{i}.mp4"
            subprocess.run(["ffmpeg", "-y", "-loglevel", "error", "-f", "lavfi", "-i", "testsrc=duration=4:size=320x240:rate=15", "-metadata", "title=Harbour inspection", *flags, str(p)], check=True)
            out["mp4"].append(p.read_bytes())
    if len(out["zip"]) < 3:
        for i in range(3):
            f = io.BytesIO()
            with zipfile.ZipFile(f, "w", zipfile.ZIP_DEFLATED) as z:
                for n, k in enumerate(("png", "docx", "pdf")):
                    z.writestr(f"folder/{n}.{k}", out[k][i])
            out["zip"].append(f.getvalue())
    return out


def directory(b):
    """Where the closing index of a file begins, or None."""
    if b[:4] == b"PK\3\4":
        end = b.rfind(b"PK\5\6")
        return struct.unpack_from("<I", b, end + 16)[0] if end >= 0 else None
    if b[:5] == b"%PDF-":
        # A linearized PDF has a first index near its start, so the last one counts.
        table, stream = b.rfind(b"\nxref"), b.rfind(b"/XRef")
        at = max(table, b.rfind(b" obj", 0, stream) - 8 if stream >= 0 else -1)
        return at if at > len(b) // 2 else None


def damaged(b):
    n = len(b)
    yield "end missing 10 %", b[:n * 9 // 10]
    yield "end missing 50 %", b[:n // 2]
    yield "beginning missing 5 %", b[n // 20:]
    r = random.Random(n)
    at, size = n * 2 // 5, max(512, n // 20)
    yield "middle overwritten 5 %", b[:at] + r.randbytes(size) + b[at + size:]
    yield "middle zeroed 5 %", b[:at] + bytes(size) + b[at + size:]
    index = directory(b)
    if index:
        yield "index missing", b[:index]
        yield "index zeroed", b[:index] + bytes(n - index)


def whole(k, b):
    """Counts components that are complete by independent checks."""
    c = Counter()
    if k == "pdf":
        for m in re.finditer(rb"(?<!end)stream\r?\n", b):
            end = b.find(b"endstream", m.end())
            if end < 0:
                c["cut streams"] += 1
                continue
            d = b[max(0, m.start() - 800):m.start()]
            d = d[d.rfind(b" obj") + 4:]
            if b"/DCTDecode" in d and b[m.end():m.end() + 2] == b"\xff\xd8":
                c["jpeg pictures"] += 1
            if b"/FlateDecode" not in d:
                continue
            z = zlib.decompressobj()
            try:
                s = z.decompress(b[m.end():end], 1 << 23)
            except zlib.error:
                c["damaged streams"] += 1
                continue
            if not z.eof:
                c["damaged streams"] += 1
            elif re.search(rb"\bBT\b.*?T[Jj]", s, re.S):
                c["text streams"] += 1
            elif b"beginbf" in s:
                c["letter tables"] += 1
            elif b"/ObjStm" in d:
                c["object streams"] += 1
    elif k in ("docx", "xlsx", "pptx", "odt", "zip"):
        main = {"docx": b"word/document.xml", "xlsx": b"xl/workbook.xml", "pptx": b"ppt/slides/slide1.xml", "odt": b"content.xml"}.get(k)
        for m in re.finditer(rb"PK\x03\x04", b):
            try:
                flags, method, _, _, crc, packed, size, n, x = struct.unpack_from("<HHHHIIIHH", b, m.start() + 6)
            except struct.error:
                continue
            name, at = b[m.start() + 30:m.start() + 30 + n], m.start() + 30 + n + x
            c["headers"] += 1
            if flags & 8:
                c["sizes after the data"] += 1
            ok = False
            if method == 8:
                z = zlib.decompressobj(-15)
                try:
                    data = z.decompress(b[at:], 1 << 25)
                    ok = z.eof
                    rest = z.unused_data[:16]
                except zlib.error:
                    ok = False
                if ok and flags & 8:
                    crc = struct.unpack_from("<I", rest, 4 if rest[:4] == b"PK\7\x08" else 0)[0] if len(rest) >= 8 else None
                ok = ok and zlib.crc32(data) == crc
            elif method == 0 and not flags & 8:
                data = b[at:at + size]
                ok = len(data) == size and zlib.crc32(data) == crc
            if ok:
                c["whole entries"] += 1
                if name == main:
                    c["whole main part"] += 1
                if name in (b"docProps/core.xml", b"meta.xml"):
                    c["whole properties"] += 1
    elif k == "tiff" and len(b) > 8:
        order = "<" if b[:2] == b"II" else ">"
        if b[:2] in (b"II", b"MM"):
            c["directory inside" if struct.unpack_from(order + "I", b, 4)[0] + 2 < len(b) else "directory lost"] += 1
    elif k == "mp4":
        c["index inside" if b"moov" in b and b.find(b"moov") + struct.unpack(">I", b[b.find(b"moov") - 4:b.find(b"moov")])[0] - 4 <= len(b) else "index lost"] += 1
    return c


def opens(k, b):
    try:
        if k == "pdf":
            out = subprocess.run(["pdftotext", "-q", "-", "-"], input=b, capture_output=True, timeout=30).stdout.decode("utf-8", "replace")
            return sum(c.isalpha() for c in out) > 100
        if k in ("docx", "xlsx", "pptx", "odt", "zip"):
            return zipfile.ZipFile(io.BytesIO(b)).testzip() is None
        if k == "mp4":
            return subprocess.run(["ffmpeg", "-v", "error", "-xerror", "-i", "-", "-f", "null", "-"], input=b, capture_output=True, timeout=30).returncode == 0
        Image.open(io.BytesIO(b)).load()
        return True
    except Exception:
        return False


def main(program):
    folder = WORK / "inventory"
    shutil.rmtree(folder, ignore_errors=True)
    folder.mkdir(parents=True)
    made, count = {}, 0
    for k, files in sources().items():
        for i, b in enumerate(files):
            for how, d in [("intact", b), *damaged(b)]:
                count += 1
                name = f"g{count:04d}"
                (folder / name).write_bytes(d)
                made[name] = (k, how, i, d)
    out = subprocess.run([program, "analyze", "--json", "--quiet", "--workers", "8", str(folder)], capture_output=True, timeout=300)
    names = {os.path.basename(f["path"]): f for f in json.loads(out.stdout)["files"]}
    table = defaultdict(lambda: dict(files=0, parser=0, named=0, format=0, holding=Counter(), whole=Counter()))
    for name, (k, how, _, d) in made.items():
        t = table[k, how]
        t["files"] += 1
        t["parser"] += bool(opens(k, d))
        t["named"] += bool(names[name]["proposal"].get("name"))
        t["format"] += names[name].get("format", "") not in ("", "application/octet-stream")
        for what, n in whole(k, d).items():
            t["holding"][what] += 1
            t["whole"][what] += n
    rows = [dict(kind=k, damage=how, **{a: dict(v) if isinstance(v, Counter) else v for a, v in t.items()}) for (k, how), t in table.items()]
    (WORK / "inventory.json").write_text(json.dumps(rows, indent=1))
    for r in rows:
        print(f"{r['kind']:5} {r['damage']:23} n={r['files']} opens={r['parser']} format={r['format']} named={r['named']}  files holding {r['holding']}")


if __name__ == "__main__":
    main(sys.argv[1])
