"""Only fetch opens network connections. All other commands work offline."""

import datetime
import hashlib
import json
import os
import re
import sys
import urllib.request
import zipfile
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1] / (".m3-private" if "--private" in sys.argv else ".m3")
LOCK = HERE / "public.json"
LIMIT = int(os.getenv("M3_FILE", 4000000))
S3 = "https://s3.eu-north-1.amazonaws.com/napierone.com/NapierOne/Data/"
os.umask(0o077)


def sha(data):
    return hashlib.sha256(data).hexdigest()


def save(path, value):
    tmp = path.with_suffix(".new")
    tmp.write_text(json.dumps(value, ensure_ascii=False, indent=2))
    tmp.replace(path)


def verify(path, digest, limit=LIMIT):
    if path.is_symlink() or not path.is_file() or path.stat().st_size > limit:
        raise ValueError("invalid file")
    data = path.read_bytes()
    if sha(data) != digest:
        raise ValueError("hash mismatch")
    return data


class Approved(urllib.request.HTTPRedirectHandler):
    def redirect_request(self, req, fp, code, msg, headers, newurl):
        check(newurl)
        return super().redirect_request(req, fp, code, msg, headers, newurl)


def check(url):
    if not url.startswith(
        (
            S3,
            "https://zenodo.org/records/",
            "https://publications.gc.ca/",
            "https://raw.githubusercontent.com/golang/go/",
        )
    ):
        raise ValueError("unapproved URL")


def fetch():
    if ROOT.name != ".m3":
        raise ValueError("public mode only")
    budget = int(os.getenv("M3_TOTAL", 260000000))
    opener = urllib.request.build_opener(Approved)
    for src in json.loads(LOCK.read_text()):
        check(src["url"])
        if not re.fullmatch("[0-9a-f]{64}", src["sha"]):
            raise ValueError("invalid source digest")
        path = ROOT / src["sha"]
        cap = int(os.getenv("M3_ARCHIVE", 45000000)) if "members" in src else LIMIT
        if path.exists():
            verify(path, src["sha"], cap)
            continue
        limit = min(budget, cap)
        if limit < src["size"]:
            raise ValueError("download budget")
        with opener.open(src["url"], timeout=90) as f:
            data = f.read(src["size"] + 1)
        if len(data) != src["size"] or sha(data) != src["sha"]:
            raise ValueError("upstream changed or incomplete download")
        tmp = path.with_suffix(".partial")
        tmp.write_bytes(data)
        tmp.replace(path)
        budget -= len(data)


def sources():
    if ROOT.name == ".m3-private":
        for path in sorted((ROOT / "inbox").iterdir()):
            if path.is_symlink() or not path.is_file():
                continue
            if path.stat().st_size > LIMIT:
                raise ValueError("private file exceeds M3_FILE")
            yield dict(
                filename=path.name,
                family="owner",
                category="private",
                license="owner supplied",
                language="unknown",
            ), path.read_bytes()
        return
    for src in json.loads(LOCK.read_text()):
        check(src["url"])
        if not re.fullmatch("[0-9a-f]{64}", src["sha"]):
            raise ValueError("invalid source digest")
        path = ROOT / src["sha"]
        if "members" not in src:
            yield src.copy(), verify(path, src["sha"])
            continue
        cap = int(os.getenv("M3_ARCHIVE", 45000000))
        if (
            path.is_symlink()
            or src["size"] > cap
            or path.stat().st_size != src["size"]
            or sha(path.read_bytes()) != src["sha"]
        ):
            raise ValueError("archive mismatch")
        with zipfile.ZipFile(path) as z:
            for name in src["members"]:
                info = z.getinfo(name)
                if info.file_size > LIMIT or info.compress_type not in (0, 8):
                    raise ValueError("unsafe member")
                with z.open(info) as f:
                    data = f.read(LIMIT + 1)
                if len(data) != info.file_size:
                    raise ValueError("bad member")
                yield dict({k: v for k, v in src.items() if k != "members"}, filename=name), data


def prepare():
    rows = {}
    budget = int(os.getenv("M3_EXPANDED", 100000000))
    for ref, data in sources():
        budget -= len(data)
        if budget < 0:
            raise ValueError("exceeded expanded corpus budget")
        digest = sha(data)
        if digest in rows:
            rows[digest]["duplicates"].append(ref["url"] if "url" in ref else ref["filename"])
            continue
        path = ROOT / digest
        if not path.exists():
            path.write_bytes(data)
        verify(path, digest)
        ext = Path(ref["filename"]).suffix.lower()[1:]
        rows[digest] = dict(
            ref,
            id=digest,
            bytes=len(data),
            format=ext,
            duplicates=[],
            acquired=datetime.datetime.fromtimestamp(path.stat().st_mtime, datetime.UTC)
            .date()
            .isoformat(),
        )
    save(ROOT / "manifest.json", dict(version="m3a-1", files=list(rows.values())))


if __name__ == "__main__":
    ROOT.mkdir(mode=0o700, exist_ok=True)
    if sys.argv[1] == "fetch":
        fetch()
    elif sys.argv[1] == "prepare":
        prepare()
    else:
        raise SystemExit("use fetch or prepare")
