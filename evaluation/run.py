"""Linux disposable per-case benchmark. Run from repository root."""

import glob
import hashlib
import io
import re
import json
import os
import subprocess
import sys
import tempfile
import time
import zipfile
from pathlib import Path


def pdf(pages):
    objects = [
        "<< /Type /Catalog /Pages 2 0 R >>",
        "",
        "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>",
        "<< /Title (Old draft) /Author (Ada) >>",
    ]
    kids = []
    for content in pages:
        kids.append(f"{len(objects)+1} 0 R")
        objects.append(
            f"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 600 800] /Resources << /Font << /F1 3 0 R >> >> /Contents {len(objects)+2} 0 R >>"
        )
        objects.append(f"<< /Length {len(content)} >>\nstream\n{content}\nendstream")
    objects[1] = f'<< /Type /Pages /Count {len(kids)} /Kids [{" ".join(kids)}] >>'
    data = "%PDF-1.4\n"
    offsets = []
    for i, obj in enumerate(objects, 1):
        offsets.append(len(data))
        data += f"{i} 0 obj\n{obj}\nendobj\n"
    start = len(data)
    data += f"xref\n0 {len(objects)+1}\n0000000000 65535 f \n"
    data += "".join(f"{o:010} 00000 n \n" for o in offsets)
    return (
        data
        + f"trailer\n<< /Root 1 0 R /Info 4 0 R /Size {len(objects)+1} >>\nstartxref\n{start}\n%%EOF\n"
    ).encode()


modules = Path(os.environ.get("M1_FIXTURES", "/tmp/m1-mod"))


def corpus():
    titles = {
        "displaylist": "Display Lists",
        "frame": "GUI-Builder Approach",
        "grid": "grid Graphics",
        "grobs": "Modifying grid",
        "interactive": "Interactive Graphics Editing",
        "locndimn": "Locations and Dimensions",
        "moveline": "Drawing Lines Between",
        "nonfinite": "Non-Finite Values",
        "plotexample": "Writing grid Code",
        "rotated": "Rotated Viewports",
        "saveload": "Saving and Loading",
        "sharing": "Graphical Objects",
        "viewports": "Working with grid Viewports",
    }
    for ext in ["doc", "xls", "ppt"]:
        yield "ole-" + ext, "office", ext, Path(
            glob.glob(
                str(modules) + "/github.com/richardlehane/mscfb@*/test/test." + ext
            )[0]
        ).read_bytes(), ""
    for name in ["rc4-40", "ascii85_flate_chain", "ascii85_zero_group"]:
        yield name, "pdf", "pdf", Path(
            glob.glob(
                str(modules) + "/github.com/ledongthuc/pdf@*/testdata/" + name + ".pdf"
            )[0]
        ).read_bytes(), {
            "rc4-40": "forty bit rc4",
            "ascii85_flate_chain": "Hello chained filters",
            "ascii85_zero_group": "Hello ASCII85",
        }[
            name
        ]
    for ext in ["docx", "pptx"]:
        buf = io.BytesIO()
        with zipfile.ZipFile(buf, "w") as z:
            if ext == "docx":
                z.writestr(
                    zipfile.ZipInfo("word/document.xml"),
                    "<document><p><t>Ocean Survey</t></p></document>",
                )
            else:
                z.writestr(zipfile.ZipInfo("ppt/presentation.xml"), "<presentation/>")
                z.writestr(
                    zipfile.ZipInfo("ppt/slides/slide1.xml"),
                    "<slide><t>Ocean Survey</t></slide>",
                )
        yield "generated-" + ext, "office", ext, buf.getvalue(), "Ocean Survey"
    yield "scan", "pdf", "pdf", pdf(
        ["q 50 0 0 50 120 540 cm BI /W 1 /H 1 /BPC 8 /CS /RGB /F /AHx ID 00ff00> EI Q"]
    ), ""
    yield "odd-font", "pdf", "pdf", pdf(
        ["BT /F1 16 Tf 22 680 Td (Caf\\351 Survey) Tj ET"]
    ), "Café Survey"
    yield "after-budget", "pdf", "pdf", pdf(
        [""] * 6 + ["BT /F1 16 Tf 22 680 Td (Ocean Survey) Tj ET"]
    ), "Ocean Survey"
    for ext in ["jpeg", "png", "gif"]:
        yield "go-" + ext, "image", ext.replace("jpeg", "jpg"), Path(
            os.environ.get("M1_GO_IMAGES", "/usr/local/go/src/image/testdata")
            + "/video-001."
            + ext
        ).read_bytes(), ""
    for ext in ["wav", "tiff", "webp"]:
        name = "sndhdr" if ext == "wav" else "python"
        yield "cpython-" + ext, "media" if ext == "wav" else "image", ext, Path(
            os.environ.get(
                "M1_PY_DATA", "/usr/local/lib/python3.13/test/test_email/data"
            )
            + "/"
            + name
            + "."
            + ext
        ).read_bytes(), ""
    for ext in ["doc", "xls", "ppt", "docx", "xlsx", "pptx"]:
        yield "fixture-" + ext, "office", ext, Path(
            glob.glob(
                str(modules)
                + "/github.com/gabriel-vasile/mimetype@*/testdata/"
                + ext
                + "."
                + ext
            )[0]
        ).read_bytes(), ""
    for f in sorted(
        Path(os.environ.get("M1_GRID", "/usr/lib/R/library/grid/doc")).glob("*.pdf")
    ):
        yield "grid-" + f.stem, "pdf", "pdf", f.read_bytes(), titles[f.stem]
    title = "BT /F1 20 Tf 50 700 Td (Ocean Survey) Tj ET"
    for key, pages in [
        ("cover", [title]),
        ("columns", [title + " BT /F1 10 Tf 300 700 Td (Right column) Tj ET"]),
        ("late", [""] * 3 + [title]),
        ("blank", [""]),
    ]:
        yield key, "pdf", "pdf", pdf(pages), "Ocean Survey" if key != "blank" else ""
    yield "damaged", "pdf", "pdf", pdf([title])[:-90], "Ocean Survey"
    yield "short", "unknown", "", b"%PDF-", ""
    yield "binary", "unknown", "", bytes(range(256)), ""
    yield "prose", "text", "txt", b"Hello, this is ordinary prose", "ordinary"
    yield "boundary", "text", "txt", b"a" * 8191 + "日記".encode(), "日記"
    yield "large", "text", "txt", b"Field survey notes\n" * 500000, "Field survey"
    yield "utf16", "text", "txt", "月曜日の報告書".encode("utf-16"), "月曜日"
    yield "latin", "text", "txt", "Résumé – équipe".encode("cp1252"), "Résumé"
    yield "json", "json", "json", b'{"project":"Ocean Survey","notes":"' + b"z" * 12000 + b'"}', "Ocean Survey"
    yield "rtf", "rtf", "rtf", rb"{\rtf1\ansi Ocean Survey\par Results}", "Ocean Survey"
    yield "mp4-header", "media", "mp4", b"\0\0\0\x18ftypisom\0\0\0\0isommp42", ""
    yield "flac-header", "media", "flac", b"fLaC\x80\0\0\x22" + bytes(34), ""
    buf = io.BytesIO()
    with zipfile.ZipFile(buf, "w") as z:
        z.writestr(zipfile.ZipInfo("word/document.xml"), "<x/>")
        z.writestr(zipfile.ZipInfo("xl/workbook.xml"), "<x/>")
    yield "ambiguous", "archive", "zip", buf.getvalue(), ""


def cases():
    rows = list(corpus())
    if len(rows) != 53 or len({row[0] for row in rows}) != 53:
        raise RuntimeError(
            f"expected 53 inputs, got {len(rows)}; verify the fixture paths"
        )
    return rows


def run():
    with tempfile.TemporaryDirectory() as tmp:
        for key, family, fmt, data, phrase in cases():
            digest = hashlib.sha256(data).hexdigest()
            for suffix in dict.fromkeys(["", ".txt", "." + fmt] if fmt else [""]):
                path = Path(tmp) / (digest[:12] + suffix)
                path.write_bytes(data)
                row = dict(
                    id=key,
                    suffix=suffix,
                    sha256=digest,
                    size=len(data),
                    expected=family,
                    format_expected=fmt,
                )
                row["phrase"] = phrase
                if len(sys.argv) > 2 and suffix:
                    path.unlink()
                    continue
                start = time.monotonic()
                try:
                    log = open(path.parent / "stdout", "w+b")
                    p = subprocess.Popen(
                        [
                            "/usr/bin/timeout",
                            "-k",
                            "1",
                            "8",
                            str(Path(sys.argv[1]).resolve()),
                            path,
                        ],
                        stdout=log,
                        stderr=subprocess.DEVNULL,
                        env={"PATH": tmp, "GOMEMLIMIT": "256MiB"},
                    )
                    try:
                        _, status, usage = os.wait4(p.pid, 0)
                        p.returncode = os.waitstatus_to_exitcode(status)
                        log.seek(0)
                        stdout = log.read(16 << 20)
                    finally:
                        log.close()
                    row["rss_kib"] = usage.ru_maxrss
                    if p.returncode:
                        row["exit"] = p.returncode
                        raise ValueError("probe failed")
                    out = json.loads(stdout.splitlines()[-1])
                    obs = out.pop("observations", None) or {}
                    out["status"] = obs.get("status")
                    out["validation"] = obs.get("validation")
                    out["body_parser"] = obs.get("bodyParser")
                    out["encoding"] = obs.get("encoding")
                    out["basis"] = obs.get("basis")
                    out["pdf_layout"] = any(
                        b.get("page") and b.get("fontSize") and "x" in b and "y" in b
                        for b in obs.get("blocks", [])
                    )
                    if "mime" in out:
                        out["mime"] = out["mime"].lstrip(".")
                    if "name" in out:
                        words = re.findall(r"[^\W_]+", phrase.casefold())
                        for engine in ("name", "recovery"):
                            out[engine + "_hit"] = (
                                all(
                                    w in re.findall(r"[^\W_]+", out[engine].casefold())
                                    for w in words
                                )
                                if words
                                else None
                            )
                    blocks = obs.get("blocks", [])
                    out["blocks"] = len(blocks)
                    out["font"] = any(b.get("fontSize", 0) > 0 for b in blocks)
                    out["pages"] = sorted(set(b["page"] for b in blocks))
                    out["truncated"] = obs.get("truncated", False)
                    out["readable"] = (
                        bool(
                            phrase in " ".join(out["text"].split())
                            and "�" not in out["text"]
                        )
                        if phrase
                        else None
                    )
                    out["preview_readable"] = (
                        bool(
                            phrase in " ".join(out["preview"].split())
                            and "�" not in out["preview"]
                        )
                        if phrase
                        else None
                    )
                    out["ordered"] = (
                        out["text"].find("Ocean Survey") >= 0
                        and out["text"].find("Right column")
                        > out["text"].find("Ocean Survey")
                        if key == "columns"
                        else None
                    )
                    for field in ["text", "preview"]:
                        value = out.pop(field)
                        out[field + "_chars"] = len(value)
                        out[field + "_match"] = (
                            phrase in " ".join(value.split()) if phrase else None
                        )
                    props = out.pop("metadata", {}) or {}
                    out["properties"] = sorted(set(props) - {"detected_subtype"})
                    out["title_ok"] = (
                        props.get("pdf:Title") == "Old draft"
                        if b"/Title (Old draft)" in data
                        else None
                    )
                    out["signals"] = len(out.get("signals") or [])
                    row.update(out)
                except (subprocess.TimeoutExpired, ValueError, IndexError) as err:
                    row["failure"] = type(err).__name__
                row["wall_ms"] = round((time.monotonic() - start) * 1000, 2)
                print(json.dumps(row, ensure_ascii=False), flush=True)
                path.unlink()


if __name__ == "__main__":
    if len(sys.argv) not in (2, 3):
        sys.exit("usage: run.py probe [reference]")
    run()
