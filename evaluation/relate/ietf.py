"""Fetches public documents with known versions and references.

    python3 -P evaluation/relate/ietf.py

Internet-Drafts are numbered revisions of one text. The index of the RFC Editor
says which RFC replaces or changes which. Both were written by others, and the
index is separate from the documents. Families are divided into two halves by a
hash of their name, before anything is read. The files stay in .m3-relate, which
git ignores.
"""

import hashlib
import json
import random
import re
import sys
import time
import urllib.error
import urllib.request
import xml.etree.ElementTree as ET
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

HOME = Path(__file__).resolve().parents[2] / ".m3-relate" / "ietf"
DRAFTS = dict(dev=40, held=110)  # families
RFCS = dict(dev=60, held=130)    # groups of RFCs that replace or change each other
EACH = 4                         # revisions of a draft


def get(url):
    for wait in (1, 4, 10):
        try:
            with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "document-comparison-test/1"}), timeout=30) as r:
                return r.read()
        except urllib.error.HTTPError as e:
            if e.code == 404:
                return None
        except OSError:
            pass
        time.sleep(wait)
    return None


def half(name):
    return "held" if hashlib.sha256(name.encode()).digest()[0] % 4 else "dev"


def keep(url, path):
    if path.exists():
        return True
    b = get(url)
    if b and len(b) < 600_000:
        path.write_bytes(b)
    return path.exists()


def main():
    HOME.mkdir(parents=True, exist_ok=True)
    index = HOME / "rfc-index.xml"
    if not keep_index(index):
        sys.exit("the index could not be fetched")
    ns = {"r": "https://www.rfc-editor.org/rfc-index"}
    drafts, links, known = [], {}, set()
    for e in ET.parse(index).getroot().findall("r:rfc-entry", ns):
        n = e.findtext("r:doc-id", "", ns)
        known.add(n)
        for kind in ("obsoletes", "updates"):
            for d in e.findall(f"r:{kind}/r:doc-id", ns):
                if d.text.startswith("RFC"):
                    links.setdefault(n, []).append((kind, d.text))
        if m := re.fullmatch(r"(draft-ietf-.+)-(\d\d)", e.findtext("r:draft", "", ns)):
            if 5 <= int(m[2]) and int(n[3:]) > 3000:
                drafts.append((m[1], int(m[2])))
    # Groups of RFCs that are connected, so that no relation joins the halves.
    parent = {}

    def root(x):
        while parent.setdefault(x, x) != x:
            x = parent[x]
        return x
    for a, all_ in links.items():
        for _, b in all_:
            parent[root(a)] = root(b)
    groups = {}
    for x in parent:
        groups.setdefault(root(x), []).append(x)
    jobs, truth = [], dict(drafts={}, rfcs={})
    for h in ("dev", "held"):
        (HOME / h).mkdir(exist_ok=True)
        mine = sorted({d for d in drafts if half(d[0]) == h}, key=lambda d: hashlib.sha256(d[0].encode()).digest())[:DRAFTS[h]]
        for name, last in mine:
            for v in sorted(random.Random(name).sample(range(last + 1), EACH)):
                f = f"{name}-{v:02d}.txt"
                jobs.append((f"https://www.ietf.org/archive/id/{f}", HOME / h / f))
                truth["drafts"][f] = [name, v]
        some = sorted((sorted(g) for g in groups.values() if 2 <= len(g) <= 6 and half(min(g)) == h), key=lambda g: hashlib.sha256(g[0].encode()).digest())
        for g in some[:RFCS[h]]:
            for x in g:
                f = f"rfc{int(x[3:])}.txt"
                jobs.append((f"https://www.rfc-editor.org/rfc/{f}", HOME / h / f))
                truth["rfcs"][f] = [[k, f"rfc{int(b[3:])}.txt"] for k, b in links.get(x, [])]
    with ThreadPoolExecutor(6) as pool:
        got = list(pool.map(lambda j: keep(*j), jobs))
    (HOME / "truth.json").write_text(json.dumps(truth))
    print(sum(got), "of", len(got), "files")


def keep_index(path):
    if not path.exists() and (b := get("https://www.rfc-editor.org/rfc-index.xml")):
        path.write_bytes(b)
    return path.exists()


if __name__ == "__main__":
    main()
