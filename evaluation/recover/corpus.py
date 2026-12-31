"""Collects intact documents for the evaluation of damaged files.

    python3 -P evaluation/recover/corpus.py choose    # asks Zenodo once, writes sources.json
    python3 -P evaluation/recover/corpus.py fetch     # downloads what sources.json lists

The files are chosen by the rules in choose() and not by looking at them: open
licence, a size limit, publication years from 2014 on, at most one file of a
kind from a record and two records of one first author. All of an author goes to
one half. Records that an earlier milestone used are left out. Downloads are
untrusted: they are only ever read, and none is kept in the repository.
"""

import hashlib
import json
import os
import re
import sys
import time
import urllib.error
import urllib.parse
import urllib.request
from collections import Counter
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = Path(os.environ.get("RECOVER_WORK") or ROOT / ".m3-recover")  # another folder keeps earlier results
SOURCES = Path(__file__).resolve().parent / "sources.json"
TITLES = WORK / "titles.json"  # kept out of the repository, like the files
WANT = {  # dev, held
    "pdf": (40, 90), "docx": (12, 20), "pptx": (10, 16), "xlsx": (10, 16), "odt": (6, 10), "ods": (3, 5), "odp": (3, 5), "zip": (5, 8), "epub": (0, 0)}
SMALLEST, LARGEST = 30_000, 3_000_000
OPEN = re.compile(r"^cc-(by(-sa)?-[0-9.]+|zero|0)|^cc0")
USED = {5554826, 14175792, 24053081, 10949378, 4994252, 24733304, 21202261, 10947437, 17855310, 7353641, 20021867, 3354194, 25072543,
        24460312, 3572061, 18328494, 25613605, 21202190, 3240296, 15598355, 6413010, 19335256, 495474, 20790009}


def get(url):
    for wait in (20, 60, 0):
        try:
            with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "corpus-builder/1.0"}), timeout=60) as r:
                return r.read(LARGEST + 5_000_000)
        except urllib.error.HTTPError as e:
            if e.code != 429 or not wait:
                raise
            time.sleep(min(90, int(e.headers.get("Retry-After") or wait)))


def half(author):
    """A third of the authors go to the development half."""
    return "dev" if hashlib.sha256(("recover " + author).encode()).digest()[0] % 3 == 0 else "held"


def choose():
    out, authors, seen = [], Counter(), set()
    for kind, want in WANT.items():
        have = Counter()
        for page in (1, 2, 3):
            for year in range(2014, 2026):
                if have["dev"] >= want[0] and have["held"] >= want[1]:
                    break
                q = urllib.parse.urlencode(dict(q=f"files.types:{kind} AND publication_date:[{year}-01-01 TO {year}-12-31]", size=25, page=page, sort="bestmatch"))
                time.sleep(1.1)
                taken = 0
                for r in json.loads(get("https://zenodo.org/api/records?" + q))["hits"]["hits"]:
                    m = r["metadata"]
                    author = (m.get("creators") or [{}])[0].get("name", "")
                    h = half(author)
                    licence = (m.get("license") or {}).get("id", "")
                    if r["id"] in USED or not author or not OPEN.match(licence) or have[h] >= want[h == "held"] or authors[author] >= 2 or (r["id"], kind) in seen or taken >= 12:
                        continue
                    for f in r.get("files", []):
                        if f["key"].lower().endswith("." + kind) and SMALLEST <= f["size"] <= LARGEST:
                            out.append(dict(record=r["id"], kind=kind, half=h, bytes=f["size"], md5=f["checksum"].removeprefix("md5:"), licence=licence))
                            seen.add((r["id"], kind))
                            authors[author] += 1
                            have[h] += 1
                            taken += 1
                            break
        print(kind, dict(have), flush=True)
    SOURCES.write_text("[\n" + ",\n".join(map(json.dumps, out)) + "\n]\n")


def path(s):
    return WORK / "raw" / s["half"] / f"{s['record']}.{s['kind']}"


def fetch():
    titles = json.loads(TITLES.read_text()) if TITLES.exists() else {}
    for s in json.loads(SOURCES.read_text()):
        p = path(s)
        if p.exists() and str(s["record"]) in titles:
            continue
        p.parent.mkdir(parents=True, exist_ok=True)
        try:
            r = json.loads(get(f"https://zenodo.org/api/records/{s['record']}"))
            titles[str(s["record"])] = r["metadata"]["title"]
            TITLES.write_text(json.dumps(titles, ensure_ascii=False, indent=0))
            key = next(f["key"] for f in r["files"] if f["checksum"] == "md5:" + s["md5"])
            b = get(f"https://zenodo.org/api/records/{s['record']}/files/{urllib.parse.quote(key)}/content")
        except Exception as e:
            print(s["record"], s["kind"], e, flush=True)
            continue
        if hashlib.md5(b).hexdigest() != s["md5"]:
            print(s["record"], s["kind"], "another checksum", flush=True)
            continue
        p.write_bytes(b)
        time.sleep(1)
    print("fetched", len(list((WORK / "raw").rglob("*.*"))), flush=True)


if __name__ == "__main__":
    dict(choose=choose, fetch=fetch)[sys.argv[1]]()
