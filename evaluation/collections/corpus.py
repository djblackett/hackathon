"""Builds a small collection of recovered files from public projects.

    python3 -P evaluation/collections/corpus.py fetch        # downloads, once
    python3 -P evaluation/collections/corpus.py build dev|held

Sources that no earlier milestone used: research packages from Zenodo with an
open licence, and documents, licences and pictures of open source projects at
three releases each. Every project goes to one half with all that is made from
it. The business papers are made up, because real ones are private.

Names, folders and file times are removed. Where a file came from, and how it
was changed, goes to truth.json beside the folder. Folder membership is one
source of evidence about a project and not proof that files belong together.
Nothing downloaded is run, and nothing is kept in the repository.
"""

import hashlib
import io
import json
import os
import random
import re
import shutil
import subprocess
import sys
import time
import urllib.error
import urllib.request
import zipfile
from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-collect"
PACKAGES = dict(
    dev=[5554826, 14175792, 24053081, 10949378, 4994252, 24733304, 21202261, 10947437],
    held=[17855310, 7353641, 20021867, 3354194, 25072543, 24460312, 3572061, 18328494, 25613605, 21202190, 3240296, 15598355, 6413010, 19335256, 495474, 20790009])
PROJECTS = dict(
    dev={"encode/httpx": ["0.16.1", "0.20.0", "0.27.0"], "theskumar/python-dotenv": ["v0.17.0", "v0.21.0", "v1.0.1"], "junegunn/fzf": ["0.18.0", "0.36.0", "v0.58.0"], "pallets/itsdangerous": ["2.0.0", "2.1.0", "2.2.0"]},
    held={"pallets/click": ["8.0.1", "8.1.0", "8.2.0"], "encode/starlette": ["0.20.0", "0.35.0", "0.46.2"], "marshmallow-code/marshmallow": ["3.0.4", "3.19.0", "4.0.0"], "fastapi/typer": ["0.4.0", "0.9.0", "0.12.3"],
          "pypa/pipx": ["1.2.0", "1.5.0", "1.7.1"], "httpie/cli": ["1.0.3", "2.6.0", "3.2.4"], "sharkdp/bat": ["v0.9.0", "v0.18.0", "v0.25.0"], "expressjs/express": ["4.4.4", "4.17.2", "v5.1.0"],
          "mochajs/mocha": ["v7.1.0", "v9.0.0", "v10.4.0"], "jqlang/jq": ["jq-1.5", "jq-1.6", "jq-1.7"]})
TEXTS, SHOWN = {".md", ".rst", ".txt", ""}, {".png", ".jpg", ".jpeg", ".gif"}
ALWAYS = re.compile(r"^(readme|licen[cs]e|copying|change(s|log)|contributing|code_of_conduct|history)", re.I)
MEDIA = re.compile(r"^(word|ppt|xl)/media/[^/]+\.(png|jpe?g)$|^Pictures/[^/]+\.(png|jpe?g)$")


def get(url):
    for wait in (30, 60, 0):
        try:
            with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "corpus-builder/1.0"}), timeout=60) as r:
                return r.read()
        except urllib.error.HTTPError as e:
            if e.code != 429 or not wait:
                raise
            time.sleep(min(120, int(e.headers.get("Retry-After") or wait)))


def fetch():
    raw = WORK / "raw"
    raw.mkdir(parents=True, exist_ok=True)

    def package(i):
        folder = raw / f"zenodo-{i}"
        if (folder / "about.json").exists():
            return
        shutil.rmtree(folder, ignore_errors=True)
        folder.mkdir()
        about = json.loads(get(f"https://zenodo.org/api/records/{i}"))
        files = [f for f in about["files"] if f["size"] < 15e6][:16]
        for n, f in enumerate(files):
            (folder / f"{n:02d}").write_bytes(get(f["links"]["self"]))
        (folder / "about.json").write_text(json.dumps(dict(source=f"https://zenodo.org/records/{i}", title=about["metadata"]["title"], licence=about["metadata"]["license"]["id"], names=[f["key"] for f in files])))

    def release(job):
        repo, tag = job
        path = raw / f"{repo.replace('/', '-')}-{tag}.zip"
        if not path.exists():
            part = path.with_suffix(".part")
            part.write_bytes(get(f"https://codeload.github.com/{repo}/zip/refs/tags/{tag}"))
            part.rename(path)

    def tried(f, x):
        try:
            f(x)
        except Exception as e:
            return f"{x}: {e}"
    # Zenodo answers few requests a minute, so its packages come one by one.
    with ThreadPoolExecutor(1) as slow, ThreadPoolExecutor(6) as pool:
        a = slow.map(lambda i: tried(package, i), sum(PACKAGES.values(), []))
        b = pool.map(lambda j: tried(release, j), [(r, t) for h in PROJECTS.values() for r, ts in h.items() for t in ts])
        for problem in filter(None, [*a, *b]):
            print(problem)


def digest(b):
    return hashlib.sha256(b if isinstance(b, bytes) else b.encode()).hexdigest()


def originals(half):
    """Yields project, line (one document over its releases), release, name, bytes."""
    for i in PACKAGES[half]:
        folder = WORK / "raw" / f"zenodo-{i}"
        if not (folder / "about.json").exists():
            continue
        for n, name in enumerate(json.loads((folder / "about.json").read_text())["names"]):
            yield f"zenodo-{i}", name, 0, name, (folder / f"{n:02d}").read_bytes()
    for repo, tags in PROJECTS[half].items():
        by = defaultdict(dict)
        for v, tag in enumerate(tags):
            path = WORK / "raw" / f"{repo.replace('/', '-')}-{tag}.zip"
            if not path.exists():
                continue
            with zipfile.ZipFile(path) as z:
                for x in z.infolist():
                    name = x.filename.split("/", 1)[-1]
                    ext = os.path.splitext(name)[1].lower()
                    if ext in TEXTS | SHOWN and 400 < x.file_size < 3e6 and not re.search(r"(^|/)(test|node_modules|vendor|\.)", name):
                        by[name][v] = z.read(x)
        always = [n for n in sorted(by) if ALWAYS.match(n)][:6]
        text = sorted((n for n in by if n not in always and os.path.splitext(n)[1].lower() in {".md", ".rst"}), key=lambda n: (-len(by[n]), digest(n)))[:9]
        shown = sorted((n for n in by if os.path.splitext(n)[1].lower() in SHOWN), key=digest)[:5]
        for n in always + text + shown:
            for v, b in by[n].items():
                yield repo, n, v, n, b


# ---- papers of made-up firms

FIRST = "Aldermoor Birchfield Corvane Dunholt Elmsgate Farrowby Greystoke Hollins Ingleby Jarrowden Kestrelton Larkhaven Marlowe Netherby Oakhurst Pennington".split()
TRADE = "Timber Optics Ceramics Hydraulics Textiles Instruments Packaging Catering Printing Fasteners".split()
FORM = ["Ltd", "GmbH", "Inc", "LLC"]
GOODS = "Hinge set|Ball valve|Linen roll|Carton, double wall|Lens cloth|Glazed tile|Hex bolt M8|Toner|Bread rolls|Pine board|Pressure gauge|Label sheet".split("|")


def papers(half, r):
    """Yields deal, kind, markdown. A deal of None belongs to no transaction."""
    firms = [f"{a} {t} {r.choice(FORM)}" for a in FIRST for t in r.sample(TRADE, 4)]
    r.shuffle(firms)
    month = lambda: f"{r.randrange(1, 28)} {r.choice('January February April May July September November'.split())} {r.randrange(2018, 2026)}"
    rows = lambda: "| Item | Quantity | Price |\n|---|---|---|\n" + "\n".join(f"| {g} | {r.randrange(1, 90)} | {r.randrange(3, 900)}.{r.randrange(10, 99)} |" for g in r.sample(GOODS, r.randrange(2, 6)))
    closing = ["Goods remain our property until paid in full.", "Please check the goods on arrival and tell us about damage within five days.", "Questions are answered by our office on weekdays.", "Payment is due within thirty days."]

    def paper(firm, title, *lines):
        return "\n\n".join([f"# {firm}", f"## {title}", f"Date: {month()}", *lines, rows(), *r.sample(closing, 2)])
    n = 30 if half == "dev" else 90
    invoices = defaultdict(list)
    for d in range(n):
        seller, buyer = r.sample(firms, 2)
        po, inv, dn, rc = f"{r.choice(['PO', 'BE', 'ORD'])}-{r.randrange(20000, 99999)}", f"{seller[:3].upper()}{r.randrange(18, 26)}-{r.randrange(1000, 9999)}", f"D{r.randrange(100000, 999999)}", f"RC-{r.randrange(10000, 99999)}"
        order = paper(buyer, "Purchase Order", f"Purchase order number: {po}", f"Supplier: {seller}")
        bill = paper(seller, "Invoice", f"Invoice number: {inv}", f"Your purchase order: {po}", f"Bill to: {buyer}")
        case = d % 10
        if case < 4:
            yield d, "order", order
            yield d, "invoice", bill
            yield d, "delivery", paper(seller, "Delivery Note", f"Delivery note number: {dn}", f"Purchase order number: {po}" if case % 2 else f"Invoice number: {inv}", f"Deliver to: {buyer}")
            if case < 2:
                yield d, "receipt", paper(seller, "Receipt", f"Receipt number: {rc}", f"Received from {buyer} for invoice {inv}")
            invoices[seller, buyer].append(inv)
        elif case == 4:  # the order is missing
            yield d, "invoice", bill
            yield d, "delivery", paper(seller, "Delivery Note", f"Delivery note number: {dn}", f"Purchase order number: {po}", f"Deliver to: {buyer}")
        elif case == 5:  # a stranger's paper with the same number
            yield d, "order", order
            yield d, "invoice", bill
            a, b = r.sample([f for f in firms if f not in (seller, buyer)], 2)
            yield None, "delivery", paper(a, "Delivery Note", f"Delivery note number: {dn}", f"Purchase order number: {po}", f"Deliver to: {b}")
        elif case == 6:  # two deals of the same two firms, and a statement that names both
            po2, inv2 = po[:-1] + str((int(po[-1]) + 3) % 10), inv[:-1] + str((int(inv[-1]) + 3) % 10)
            yield d, "order", order
            yield d, "invoice", bill
            yield (d, 2), "order", paper(buyer, "Purchase Order", f"Purchase order number: {po2}", f"Supplier: {seller}")
            yield (d, 2), "invoice", paper(seller, "Invoice", f"Invoice number: {inv2}", f"Your purchase order: {po2}", f"Bill to: {buyer}")
            yield f"names {d} {(d, 2)}", "statement", paper(seller, "Statement of Account", f"Customer: {buyer}", f"Invoice number: {inv}", f"Invoice number: {inv2}")
        elif case == 7:  # another order that reuses the number, years later
            yield d, "order", order
            yield (d, 2), "order", paper(buyer, "Purchase Order", f"Purchase order number: {po}", f"Supplier: {r.choice([f for f in firms if f not in (seller, buyer)])}")
            yield d, "invoice", bill
        elif case == 8:  # a letter about the invoice
            yield d, "order", order
            yield d, "invoice", bill
            yield d, "letter", f"# {buyer}\n\nTo {seller}\n\nDate: {month()}\n\nInvoice number: {inv}\n\nThank you for your invoice. Two of the parts arrived late, and one of them does not fit. We ask you to collect it and to send another one before the end of the month. The rest of the delivery is in good order and will be paid as agreed."
        else:  # nothing is shared but the firms
            yield d, "order", order
            yield (d, 2), "invoice", bill.replace(f"Your purchase order: {po}\n\n", "")


def pandoc(md, ext):
    out = subprocess.run(["pandoc", "-f", "gfm", "-t", dict(txt="plain", md="gfm").get(ext, ext), "-s", "-o", "-"], input=md.encode(), capture_output=True, timeout=60)
    return out.stdout if out.returncode == 0 else b""


def build(half):
    from PIL import Image, ImageFile
    ImageFile.LOAD_TRUNCATED_IMAGES = False
    r = random.Random("collections " + half)
    folder = WORK / half
    if folder.exists():
        shutil.rmtree(folder)  # made here
    folder.mkdir(parents=True)
    out = []  # about, bytes, extension

    def put(b, ext, **about):
        out.append((about, b, ext))
        return len(out) - 1
    jobs = []
    for project, line, release, name, b in originals(half):
        ext = os.path.splitext(name)[1].lower()
        about = dict(project=project, line=f"{project}:{os.path.splitext(line)[0] if project in PROJECTS[half] else line}", release=release, name=name)
        at = put(b, ext, **about)
        if ext in SHOWN and r.random() < .6:
            try:
                p = Image.open(io.BytesIO(b))
                p.load()
            except Exception:
                continue
            if min(p.size) < 200 or getattr(p, "n_frames", 1) > 1:
                continue
            q = p.convert("RGB")

            def saved(p, quality=82):
                f = io.BytesIO()
                p.save(f, "JPEG", quality=quality)
                return f.getvalue()
            put(saved(q.resize((q.width * 3 // 4, q.height * 3 // 4))), ".jpg", **about, made="resized", of=at)
            if r.random() < .6:
                w, h = q.width * 7 // 10, q.height * 7 // 10
                x, y = r.randrange(q.width - w), r.randrange(q.height - h)
                f = io.BytesIO()
                q.crop((x, y, x + w, y + h)).save(f, "PNG")
                put(f.getvalue(), ".png", **about, made="cropped", of=at)
            if r.random() < .5 and len(b) > 20000:
                put(b[:len(b) * 7 // 10], ext, **about, made="cut", of=at)
        elif ext == ".pdf" and len(b) > 80000 and r.random() < .5:
            put(b[:len(b) * r.randrange(5, 9) // 10], ext, **about, made="cut", of=at)
        elif ext in (".docx", ".pptx", ".odt", ".xlsx"):
            try:
                z = zipfile.ZipFile(io.BytesIO(b))
                inside = [x for x in z.infolist() if MEDIA.match(x.filename) and 2000 < x.file_size < 5e6]
            except zipfile.BadZipFile:
                continue
            for x in r.sample(inside, min(len(inside), 3)):
                put(z.read(x), os.path.splitext(x.filename)[1].lower(), project=project, line=f"{project}:{line}:{x.filename}", release=0, name=x.filename, made="embedded", of=at)
        elif ext == ".md" and r.random() < .2:
            jobs.append((b, about, at))
    with ThreadPoolExecutor(6) as pool:
        for (b, about, at), made in zip(jobs, pool.map(lambda j: pandoc(j[0].decode("utf-8", "replace"), "docx"), jobs)):
            if made:
                put(made, ".docx", **about, made="converted", of=at)
        deals = [(d, k, md, r.choice(["docx", "txt", "html", "md", "rtf", "odt"])) for d, k, md in papers(half, r)]
        for (d, k, md, ext), made in zip(deals, pool.map(lambda j: pandoc(j[2], j[3]), deals)):
            put(made, "." + ext, project="papers", line=f"paper {len(out)}", release=0, name=k, **(dict(names=d[6:]) if str(d).startswith("names") else dict(deal=None if d is None else str(d))))
    for at in sorted(r.sample(range(len(out)), len(out) // 12)):
        about, b, ext = out[at]
        put(b, ext, **{k: v for k, v in about.items() if k not in ("made", "of")}, made="copy", of=at)

    truth, order = {}, list(range(len(out)))
    r.shuffle(order)
    names = {}
    for k in order:
        names[k] = f"f{r.randrange(16 ** 7):07x}"
        ext = out[k][2]
        names[k] += "" if r.random() < .25 else r.choice([".dat", ".tmp", ".doc"]) if r.random() < .12 else ext
    for k, (about, b, _) in enumerate(out):
        (folder / names[k]).write_bytes(b)
        os.utime(folder / names[k], (1700000000, 1700000000))
        truth[names[k]] = about | ({"of": names[about["of"]]} if "of" in about else {}) | dict(sha=digest(b))
    (WORK / f"{half}-truth.json").write_text(json.dumps(truth, indent=1))
    count = defaultdict(int)
    for t in truth.values():
        count[t.get("made", "original")] += 1
    print(half, len(truth), "files,", len({t["project"] for t in truth.values()}), "projects", dict(count))


if __name__ == "__main__":
    if sys.argv[1] == "fetch":
        fetch()
    else:
        build(sys.argv[2])
