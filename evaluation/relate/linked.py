"""Measures `relate --versions --references` against known truth.

    python3 -P evaluation/relate/linked.py dev|held  [program]   # made from real texts
    python3 -P evaluation/relate/linked.py ietf-dev|ietf-held [program]  # see ietf.py
    python3 -P evaluation/relate/linked.py shots-dev|shots-held [program]  # needs Tesseract
    python3 -P evaluation/relate/linked.py old-dev [program]     # documents of texts.py

The two halves share no source text. Rules are set on `dev` alone. Only counts
are printed, never names or contents. The sources are manual pages of sections
that texts.py does not use, and documents of installed packages.
"""

import json
import os
import random
import re
import shutil
import subprocess
import sys
from collections import Counter, defaultdict
from concurrent.futures import ProcessPoolExecutor, ThreadPoolExecutor
import multiprocessing
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
import texts as T  # noqa: E402

ROOT, WORK = T.ROOT, T.WORK
OPTIONS = ["--versions", "--references"]


def tool(program, folder, *more):
    out = WORK / f"linked-report-{os.getpid()}.json"
    out.unlink(missing_ok=True)
    p = subprocess.run([program, "relate", *OPTIONS, "--quiet", "--workers", "12", "--report", str(out), *more, "."], cwd=folder, capture_output=True, text=True)
    if p.returncode not in (0, 3):
        sys.exit(p.stderr)
    r = json.loads(out.read_text())
    out.unlink()
    r["path"] = {f["id"]: os.path.normpath(f["path"]) for f in r["files"]}
    return r


def rate(right, n):
    return dict(right=right, of=n, share=round(right / n, 4) if n else None, wrong_upper_95=T.upper(n - right, n) if n else None)


def groups_of(r):
    """The files that stand behind the first file of a text group or of copies."""
    same = {}
    for g in r["copies"] + r.get("texts", []):
        for i in g["files"]:
            same.setdefault(i, set()).update(g["files"])
    return lambda i: same.get(i, {i})


def orders(r, key):
    """Every stated order, also that which follows from listed steps, as right
    or wrong. key returns (family, place in it, orderable) of a path."""
    c = Counter()
    for f in r.get("families", []):
        nxt = defaultdict(set)
        for s in f.get("steps", []):
            nxt[s["earlier"]].add(s["later"])
        for a in f["files"]:
            seen, todo = set(), list(nxt[a])
            while todo:
                b = todo.pop()
                if b not in seen:
                    seen.add(b)
                    todo += nxt[b]
            for b in seen:
                x, y = key(r["path"][a]), key(r["path"][b])
                c["other family" if x[0] != y[0] else "right" if x[1] < y[1] else "wrong"] += 1
    return c


# ---- documents of the IETF


def ietf(program, half):
    folder = WORK / "ietf" / half
    truth = json.loads((WORK / "ietf" / "truth.json").read_text())
    drafts, rfcs = truth["drafts"], truth["rfcs"]
    r = tool(program, folder)
    path = r["path"]
    files = sorted(p.name for p in folder.iterdir())
    out = dict(files=len(files), complete=r["complete"], incomplete=r.get("incomplete", []), seconds=r["millis"] / 1000)

    # An RFC that replaces another one is a later version of it, and the numbers
    # follow time.
    parent = {}

    def root(x):
        while parent.setdefault(x, x) != x:
            x = parent[x]
        return x
    for a, links in rfcs.items():
        for k, b in links:
            if k == "obsoletes":
                parent[root(a)] = root(b)
    key = lambda p: tuple(drafts[p]) if p in drafts else (root(p), int(p[3:-4]))
    fam = Counter()
    pairs = Counter()
    for f in r.get("families", []):
        names = [path[i] for i in f["files"]]
        kinds = {key(n)[0] for n in names}
        fam["families"] += 1
        fam["with several documents"] += len(kinds) > 1
        for i, a in enumerate(names):
            for b in names[i + 1:]:
                pairs["one document" if key(a)[0] == key(b)[0] else "different"] += 1
        fam["order " + f["order"]] += 1
        fam["contradictory"] += bool(f.get("conflicts"))
    by = defaultdict(list)
    for f in files:
        if f in drafts:
            by[drafts[f][0]].append(f)
    replaced = {tuple(sorted((a, b))) for a, l in rfcs.items() for k, b in l if k == "obsoletes" and a in files and b in files}
    possible = sum(len(v) * (len(v) - 1) // 2 for v in by.values())
    found = orders(r, key)
    n = found["right"] + found["wrong"] + found["other family"]
    out["families"] = dict(fam)
    out["version_pairs"] = rate(pairs["one document"], sum(pairs.values())) | dict(existing_drafts=possible, existing_rfcs=len(replaced))
    out["order"] = rate(found["right"], n) | dict(wrong=found["wrong"], other_family=found["other family"])
    # Independent families matter more than pairs.
    wrong = {key(path[s["later"]])[0] for f in r.get("families", []) for s in f.get("steps", []) if key(path[s["earlier"]])[0] != key(path[s["later"]])[0] or key(path[s["earlier"]])[1] > key(path[s["later"]])[1]}
    ordered = {key(path[s["later"]])[0] for f in r.get("families", []) for s in f.get("steps", [])}
    out["ordered_families"] = rate(len(ordered - wrong), len(ordered)) | dict(existing_drafts=len(by))

    want = {"obsoletes": set(), "updates": set()}
    for a, links in rfcs.items():
        for k, b in links:
            if a in files and b in files:
                want[k].add((a, b))
    for kind, k in (("says-it-replaces", "obsoletes"), ("says-it-amends", "updates")):
        got = {(path[x["from"]], path[x["to"]]) for x in r["relations"] if x["type"] == kind and x.get("to")}
        rf = {g for g in got if g[0] in rfcs and g[1] in rfcs}
        out[kind] = rate(len(rf & want[k]), len(rf)) | dict(existing=len(want[k]), found=len(rf & want[k]), by_strength=dict(Counter(x["strength"] for x in r["relations"] if x["type"] == kind)))
        out[kind]["wrong"] = len(rf - want[k])
        if half == "dev":
            print(kind, sorted(rf - want[k])[:8], sorted(want[k] - rf)[:8], file=sys.stderr)
    # A reference is right when the text of one names the number of the other.
    text = {f: (folder / f).read_text(errors="replace") for f in files}
    right, all_, wrongs = 0, 0, []
    for x in r["relations"]:
        if x["type"] != "refers-to" or not x.get("to"):
            continue
        a, b = path[x["from"]], path[x["to"]]
        all_ += 1
        if b in rfcs:
            ok = re.search(rf"RFC[\s-]*0*{b[3:-4]}\b", text[a]) is not None or b in [l[1] for l in rfcs.get(a, [])]
        else:
            ok = drafts[b][0] in text[a]
        right += ok
        if not ok:
            wrongs.append((a, b))
    exist = sum(1 for a in files for b in files if a != b and b in rfcs and re.search(rf"RFC[\s-]?{b[3:-4]}\b", text[a]))
    out["refers-to"] = rate(right, all_) | dict(rfcs_named_somewhere=exist)
    if half == "dev":
        print("refs", wrongs[:8], file=sys.stderr)
    out["refers_to_unsure"] = sum(x["type"] == "refers-to" and not x.get("to") for x in r["relations"])
    return out


# ---- made from real texts

# What is made from one source, with its share. A text is never used twice.
CASES = {
    "numbered": 4, "dated": 2, "declared": 2, "silent": 3, "conflicting": 2, "partial-order": 2, "prefix": 2,   # versions
    "rewritten": 2, "rewritten-same-id": 2, "moved": 2, "small-edit-other-format": 4,
    "converted": 9, "next-version-other-format": 3,                                                              # formats
    "part": 2, "page": 3, "own-ids": 3, "same-title": 2, "quoted": 2,                                            # something else
}
VERSIONS = ("numbered", "dated", "declared", "silent", "conflicting", "partial-order", "prefix", "rewritten", "rewritten-same-id", "moved", "small-edit-other-format", "next-version-other-format")
STATED = ("numbered", "dated", "declared", "partial-order", "rewritten-same-id", "next-version-other-format")
SOURCES = dict(dev=230, held=620)


def sources(half):
    """Texts that texts.py never used: other sections, and installed packages."""
    paths = defaultdict(list)
    for section in ("2", "3", "4", "6", "3pm", "3ssl"):
        for p in Path(f"/usr/share/man/man{section}").glob("*.gz"):
            if p.exists():
                # OpenSSL and the like have hundreds of pages from one hand.
                paths[p.name[:7].lower()].append(p)
    for release in T.NODE.iterdir():
        for p in (release / "lib/node_modules").rglob("README.md"):
            paths["npm " + p.parent.name].append(p)
    for root in ("/usr/lib/python3", "/usr/local/lib/python3.13", "/usr/share/doc"):
        for ext in ("*.rst", "README*", "*.md"):
            for p in Path(root).rglob(ext):
                if p.is_file() and p.suffix in (".rst", ".md", ".txt", ""):
                    paths["doc " + p.parent.name].append(p)
    names = sorted((n for n in paths if (int(T.digest("linked" + n)[:4], 16) % 7 < 2) == (half == "dev")), key=T.digest)

    def load(name):
        p = max(sorted(paths[name]), key=lambda p: p.stat().st_size)
        if p.stat().st_size > 60000:
            return []
        if p.suffix == ".gz":
            return T.blocks(subprocess.run(f"zcat -- '{p}' | pandoc --sandbox -f man -t gfm --wrap=none", shell=True, capture_output=True, text=True).stdout)
        kind = "gfm" if p.suffix == ".md" else "rst"
        return T.blocks(T.run("pandoc", "--sandbox", "-f", kind, "-t", "gfm", "--wrap=none", str(p)))
    kept, seen = [], set()
    with ThreadPoolExecutor(T.WORKERS) as pool:
        for name, b in zip(names[:SOURCES[half] * 3], pool.map(load, names[:SOURCES[half] * 3])):
            most, n, cut = random.Random(name).choice((250, 500, 1200)), 0, []
            for x in b:
                if n >= most:
                    break
                cut.append(x)
                n += len(T.words(x))
            if n < 150 or len(cut) < 7:
                continue
            w = T.words("\n".join(cut))
            runs = {" ".join(w[i:i + 8]) for i in range(len(w) - 7)}
            if len(runs & seen) > 4:
                continue
            seen |= runs
            kept.append((name, cut))
            if len(kept) == SOURCES[half]:
                break
    return kept


FORM = {"invoice": ("Invoice", "Invoice number"), "order": ("Purchase order", "PO number"), "delivery": ("Delivery confirmation", "Delivery note no."), "report": ("Report", "Report number")}
SUFFIX = ["Ltd", "Inc", "GmbH", "LLC", "Limited", "plc"]


def make(half, folder):
    kept = sources(half)
    r0 = random.Random("linked" + half)
    spare = [b for _, c in kept[len(kept) * 17 // 20:] for b in c if T.prose(b)]
    r0.shuffle(spare)
    kept = kept[:len(kept) * 17 // 20]
    print(f"{len(kept)} sources, {len(spare)} spare paragraphs", file=sys.stderr)
    donor = lambda: spare.pop() if spare else sys.exit("too few spare paragraphs")
    jobs, truth, count = [], {}, iter(range(10 ** 9))

    def put(md, ext, r, **about):
        name = f"{r.randrange(256):02x}/{r.randrange(16 ** 8):08x}{next(count)}.{ext}"
        truth[name] = about | dict(ext=ext)
        jobs.append((md, folder / name))
        return name

    def edit(b, r, share=.12):
        b = list(b)
        plain = [i for i, x in enumerate(b) if T.prose(x)] or list(range(len(b)))
        for i in r.sample(plain, max(1, round(len(plain) * share))):
            b[i] = r.choice([lambda: T.change_words(b[i], .5, r), lambda: donor() if spare else b[i] + " This was added.", lambda: b[i] + "\n\nThis paragraph was read again and approved by two people of the office."])()
        return b
    wanted = [c for c, n in CASES.items() for _ in range(n)]
    random.Random(1).shuffle(wanted)
    day = lambda r, n: f"{r.randrange(1, 28)} {['January', 'February', 'March', 'April', 'June', 'July', 'August', 'October', 'November'][n % 9]} {2015 + n // 9}"
    for g, (name, b) in enumerate(kept):
        r = random.Random("l" + name)
        case = wanted[g % len(wanted)]
        ext = r.choice(T.FORMATS)
        some = lambda: ext if r.random() < .5 else r.choice(T.FORMATS)
        title = "# " + " ".join(w.capitalize() for w in r.sample(re.findall(r"\b[a-z]{5,10}\b", " ".join(b)) or ["manual", "guide"], 2)) + " " + r.choice(["Manual", "Guide", "Handbook", "Policy"])
        text = lambda head, body: "\n\n".join([title, *head, *body])
        about = lambda v, **m: dict(group=g, case=case, version=v, **m)
        code = f"{r.choice('ABCDEFGH')}{r.choice('KLMNPQRS')}-{r.randrange(1000, 99999)}"
        start = r.randrange(0, 40)
        if case in ("numbered", "partial-order", "next-version-other-format", "conflicting"):
            word = r.choice(["Version", "Revision", "Rev."])
            n = 3 if case in ("numbered", "partial-order") else 2
            major = r.randrange(1, 9)
            if word == "Version":
                stamps = [f"{major}.{i}" for i in sorted(r.sample(range(12), n))]
            elif r.random() < .3:
                stamps = sorted(r.sample("ABCDEFGHJK", n))
            else:
                stamps = [str(i) for i in sorted(r.sample(range(1, 13), n))]
            body, dated = b, r.random() < .5 or case == "conflicting"
            for v in range(n):
                head = [f"{word} {stamps[v]}"]
                if case == "partial-order" and v == 1:
                    head = []
                elif dated:
                    head.append("Date: " + day(r, start + (3 * v if case != "conflicting" else 9 - 3 * v)))
                e = some() if case != "next-version-other-format" else T.FORMATS[(T.FORMATS.index(ext) + v) % len(T.FORMATS)]
                put(text(head, body), e, r, **about(v, stated=bool(head)))
                body = edit(body, r) if case != "next-version-other-format" else body
        elif case == "dated":
            for v, s in enumerate(("Draft", "Final")):
                put(text([s, "Date: " + day(r, start + 4 * v)], b if v == 0 else edit(b, r)), some(), r, **about(v))
        elif case == "declared":
            put(text([f"Report number: {code}"], b), some(), r, **about(0))
            put(text([f"Report number: {code[:-1]}{(int(code[-1]) + 1) % 10}7", f"This report {r.choice(['supersedes', 'replaces'])} report {code}."], edit(b, r)), some(), r, **about(1))
        elif case == "silent":
            put(text([], b), some(), r, **about(0))
            put(text([], edit(b, r)), some(), r, **about(1))
        elif case == "prefix":
            put(text([], b[:max(4, len(b) * 4 // 5)]), some(), r, **about(0))
            put(text([], b), some(), r, **about(1))
        elif case.startswith("rewritten"):
            other = [donor() if i % 5 in (1, 3) and T.prose(x) and len(spare) > 40 else x for i, x in enumerate(b)]
            for v, body in enumerate((b, other)):
                put(text([f"Document ID: {code}", f"Revision {v + 1}"] if case.endswith("id") else [], body), some(), r, **about(v))
        elif case == "moved":
            i, j = sorted(r.sample(range(1, len(b)), 2))
            put(text([], b), some(), r, **about(0))
            put(text([], b[:i] + b[j:] + b[i:j]), some(), r, **about(1))
        elif case == "small-edit-other-format":
            plain = [i for i, x in enumerate(b) if T.prose(x)] or [0]
            i, body = r.choice(plain), list(b)
            w = body[i].split(" ")
            k = r.randrange(len(w))
            w[k] = r.choice(["not", "never", "always", "2025", "seven", "about"])
            body[i] = " ".join(w)
            two = r.sample(T.FORMATS, 2)
            put(text([], b), two[0], r, **about(0))
            put(text([], body), two[1], r, **about(1))
        elif case == "converted":
            for e in r.sample(T.FORMATS, 2):
                put(text([], b), e, r, **about(0))
        elif case in ("part", "page"):
            put(text([], b), "pdf", r, **about(0))
            n = max(2, len(b) // 3)
            i = r.randrange(0, len(b) - n)
            if case == "part":
                put("\n\n".join(b[i:i + n]), some(), r, **about(1))
            else:
                truth[f"{r.randrange(256):02x}/{r.randrange(16 ** 8):08x}{next(count)}.pdf"] = about(1, ext="pdf", page_of=len(jobs) - 1)
        elif case == "own-ids":
            firm = f"{r.choice(T.LAST)} {r.choice(T.PLACE)} {r.choice(SUFFIX)}"
            for v in range(2):
                put("\n\n".join([f"# {firm}", "## Report", f"Report number: {code[:-1]}{v}{r.randrange(9)}", *b]), some(), r, **dict(group=(g, v), case=case, version=0))
        elif case == "same-title":
            half_of = len(b) // 2
            for v, part in enumerate((b[:half_of], b[half_of:])):
                put(text(["Version 1.2", "Date: 3 March 2021", "## Introduction and Summary"], part), some(), r, **dict(group=(g, v), case=case, version=0))
        else:
            q, half_of = donor() + " " + donor(), len(b) // 2
            put("\n\n".join(b[:half_of] + [q]), some(), r, **dict(group=(g, 0), case=case, version=0))
            put("\n\n".join([q] + b[half_of:]), some(), r, **dict(group=(g, 1), case=case, version=0))

    # Transactions. Links are pairs (document, document it names).
    r, links, projects, names = r0, [], defaultdict(list), {}
    doubt = []  # references that fit several documents, or a stranger's
    firms = []
    while len(firms) < 60:
        f = f"{r.choice(T.LAST)} {r.choice(T.PLACE + ['Tools', 'Paper', 'Foods', 'Glass', 'Print'])} {r.choice(SUFFIX)}"
        if f not in firms:
            firms.append(f)
    rows = lambda: "\n".join(f"| {r.choice(T.THING)} | {r.randrange(1, 30)} | {T.money(r)} |" for _ in range(r.randrange(1, 6)))
    table = lambda: f"| Description | Quantity | Amount |\n|---|---|---|\n{rows()}\n\nTotal: {T.money(r)}"
    small = ["docx", "odt", "pdf", "txt", "html", "md", "rtf"]

    def paper(kind, issuer, own, fields, sentence="", known=True):
        head = f"# {issuer}\n\n" if known else ""
        t, label = FORM[kind]
        body = "\n\n".join([f"## {t}", f"{label}: {own}" if own else "", f"Date: {T.date(r)}", *fields, table(), sentence, "Thank you for your business. Please pay within thirty days."])
        return put(head + body, r.choice(small), r, group=("t", next(count)), case="transaction", version=0, kind=kind)
    sets = 45 if half == "dev" else 130
    for i in range(sets):
        a, c = r.sample(firms, 2)
        po, inv, dn = f"PO-{r.randrange(10000, 99999)}", f"{a[:2].upper()}-{r.randrange(2019, 2026)}-{r.randrange(1000, 9999)}", f"DN{r.randrange(100000, 999999)}"
        kind = i % 9
        project = f"PRJ-{r.randrange(1000, 9999)}"
        if kind <= 4:  # an order, its invoice and its delivery
            field = [f"Project code: {project}"] if kind == 0 else []
            o = paper("order", c, po, [f"Supplier: {a}", *field])
            v = paper("invoice", a, inv, [f"Purchase order: {po}", f"Bill to: {c}", *field])
            d = paper("delivery", a, dn, [f"Deliver to: {c}", *field] + ([f"Invoice: {inv}"] if kind % 2 else []), "" if kind % 2 else f"These goods were delivered for invoice {inv}.")
            links += [(v, o), (d, v)]
            if field:
                projects[project] += [o, v, d]
        elif kind == 5:  # two suppliers with one number, and a delivery that names one supplier or none
            n, b2 = f"{r.randrange(100, 99999):05d}", r.choice([f for f in firms if f not in (a, c)])
            x, y = paper("invoice", a, n, [f"Bill to: {c}"]), paper("invoice", b2, n, [f"Bill to: {r.choice([f for f in firms if f not in (a, b2, c)])}"])
            d = paper("delivery", a, dn, [f"Invoice: {n}"])
            links.append((d, x))
            doubt.append((paper("delivery", "", f"DN{r.randrange(100000, 999999)}", [f"Invoice: {n}"], known=False), x, y))
        elif kind == 6:  # a reference to an invoice of somebody else
            v = paper("invoice", a, inv, [f"Bill to: {c}"])
            b2 = r.choice([f for f in firms if f not in (a, c)])
            doubt.append((paper("delivery", b2, dn, [f"Invoice: {inv}"]), v))
        elif kind == 7:  # one number on two different invoices of one supplier
            x, y = paper("invoice", a, inv, [f"Bill to: {c}"]), paper("invoice", a, inv, [f"Bill to: {c}"])
            doubt.append((paper("delivery", a, dn, [f"Invoice: {inv}"]), x, y))
        else:  # the reference has a wrong digit
            v = paper("invoice", a, inv, [f"Bill to: {c}"])
            paper("delivery", a, dn, [f"Invoice: {inv[:-1]}{(int(inv[-1]) + 1) % 10}"])
    # Two projects that share a document must stay apart.
    for i in range(sets // 9):
        p, q, a = f"PRJ-{r.randrange(1000, 9999)}", f"PRJ-{r.randrange(1000, 9999)}", r.choice(firms)
        rep = lambda *codes: paper("report", a, f"R-{r.randrange(10000, 99999)}", [f"Project code: {c}" for c in codes])
        x, y, z = rep(p), rep(p, q), rep(q)
        projects[p] += [x, y]
        projects[q] += [y, z]

    with ThreadPoolExecutor(T.WORKERS) as pool:
        # The tool that prints PDFs cannot place every table, and texts.py refuses
        # pages that could load something.
        def attempt(j):
            try:
                T.write(*j)
            except (ValueError, AssertionError):
                j[1].unlink(missing_ok=True)
                return j[1].relative_to(folder).as_posix()
        unprinted = [n for n in pool.map(attempt, jobs) if n]
    for n in unprinted:
        del truth[n]
    links = [l for l in links if not set(l) & set(unprinted)]
    print(f"{len(unprinted)} files could not be printed", file=sys.stderr)
    for name, t in list(truth.items()):
        if (i := t.pop("page_of", None)) is not None:
            if not jobs[i][1].exists():
                del truth[name]
                continue
            from pypdf import PdfReader, PdfWriter
            pages = PdfReader(jobs[i][1]).pages
            if len(pages) < 2:
                del truth[name]
                continue
            w = PdfWriter()
            w.add_page(pages[random.Random(name).randrange(len(pages))])
            (folder / name).parent.mkdir(exist_ok=True)
            w.write(folder / name)
    return dict(files=truth, links=links, doubt=doubt, projects=dict(projects), sources=len(kept))


def corpus(half):
    recipe = T.digest(Path(__file__).read_text().split("# ---- made from real texts")[1].split("def corpus")[0])[:10]
    folder = WORK / f"linked-{half}-{recipe}"
    about = folder.with_suffix(".json")
    if not about.exists():
        for o in WORK.glob(f"linked-{half}-*"):
            shutil.rmtree(o) if o.is_dir() else o.unlink()  # made here
        folder.mkdir(parents=True)
        about.write_text(json.dumps(make(half, folder)))
    return folder, json.loads(about.read_text())


def truth_of(a, b):
    """What two files are to each other."""
    if a["group"] != b["group"]:
        return "different"
    if a["case"] in ("part", "page"):
        return "part"
    return "same" if a["version"] == b["version"] else "version"


def made(program, half):
    folder, t = corpus(half)
    files = t["files"]
    r = tool(program, folder)
    path, same = r["path"], groups_of(r)
    out = dict(files=len(files), sources=t["sources"], complete=r["complete"], incomplete=r.get("incomplete", []), seconds=r["millis"] / 1000)
    F = lambda i: files[path[i]]
    # Readings of pairs.
    got, said = defaultdict(Counter), {}
    for x in r["relations"]:
        if x.get("reading") and x.get("to") and x["type"] in ("text-within", "overlaps-text", "shares-passage", "same-text"):
            w = x["reading"]["what"]
            got[w][truth_of(F(x["from"]), F(x["to"]))] += 1
            for a in same(x["from"]):
                for b in same(x["to"]):
                    said[frozenset((path[a], path[b]))] = w
    for g in r.get("texts", []):
        for i, a in enumerate(g["files"]):
            for b in g["files"][i + 1:]:
                w = (g.get("reading") or {}).get("what", "same text")
                got["equal text, " + w][truth_of(F(a), F(b))] += 1
                said[frozenset((path[a], path[b]))] = w
    out["readings"] = {k: dict(v) for k, v in sorted(got.items())}
    right = {"converted": "same", "revised": "version", "other-document": "different"}
    out["precision"] = {k: rate(got[k][v], sum(got[k].values())) for k, v in right.items() if got[k]}
    # Families: files of one family must be one document.
    fam, member = Counter(), {}
    for n, f in enumerate(r.get("families", [])):
        fam["families"] += 1
        fam["order " + f["order"]] += 1
        fam["contradictory"] += bool(f.get("conflicts"))
        fam["with several documents"] += len({json.dumps(F(i)["group"]) for i in f["files"]}) > 1
        for i in f["files"]:
            for j in same(i):
                member[path[j]] = n
    out["families"] = dict(fam)
    by = defaultdict(list)
    for name, a in files.items():
        by[json.dumps(a["group"])].append(name)
    recall, order = defaultdict(Counter), defaultdict(Counter)
    steps = defaultdict(set)
    for f in r.get("families", []):
        nxt = defaultdict(set)
        for s in f.get("steps", []):
            nxt[s["earlier"]].add(s["later"])
        for a in f["files"]:
            seen, todo = set(), list(nxt[a])
            while todo:
                b = todo.pop()
                if b not in seen:
                    seen.add(b)
                    todo += nxt[b]
            for x in same(a):
                for b in seen:
                    for y in same(b):
                        steps[path[x]].add(path[y])
    for names in by.values():
        for i, a in enumerate(names):
            for b in names[i + 1:]:
                x, y = files[a], files[b]
                if x["case"] in VERSIONS and x["version"] != y["version"]:
                    recall[x["case"]]["family" if a in member and member[a] == member.get(b) else said.get(frozenset((a, b)), "not found")] += 1
                    early, late = (a, b) if x["version"] < y["version"] else (b, a)
                    order[x["case"]]["right" if late in steps[early] else "wrong" if early in steps[late] else "none"] += 1
                elif x["case"] in ("converted", "part", "page"):
                    recall[x["case"]]["family" if a in member and member[a] == member.get(b) else said.get(frozenset((a, b)), "not found")] += 1
    for case in ("own-ids", "same-title", "quoted"):
        first = {json.dumps(a["group"]): n for n, a in files.items() if a["case"] == case}
        for k, a in first.items():
            g = json.loads(k)
            if g[1] == 0 and (b := first.get(json.dumps([g[0], 1]))):
                recall[case]["family" if a in member and member[a] == member.get(b) else said.get(frozenset((a, b)), "not found")] += 1
    out["found"] = {k: dict(v) for k, v in sorted(recall.items())}
    out["orders"] = {k: dict(v) for k, v in sorted(order.items())}
    total = sum((v for v in order.values()), Counter())
    stated = sum((order[c] for c in STATED), Counter())
    out["order"] = rate(total["right"], total["right"] + total["wrong"]) | dict(wrong=total["wrong"], stated_pairs=sum(stated.values()), stated_found=stated["right"],
                                                                              must_have_none=sum(sum(order[c].values()) for c in order if c not in STATED), had_none=sum(order[c]["none"] for c in order if c not in STATED))
    # Pages.
    pages = Counter()
    for x in r["relations"]:
        if x["type"] == "pages-of":
            if not x.get("to"):
                pages["several fit"] += 1
            else:
                a, b = F(x["from"]), F(x["to"])
                pages["right" if a["group"] == b["group"] and a["version"] == 1 and b["version"] == 0 else "wrong"] += 1
    out["pages"] = dict(pages) | dict(existing=sum(a["case"] == "page" and a["version"] == 1 for a in files.values()))
    # References. Two formats of one text stand for each other.
    want = {tuple(x) for x in t["links"]}
    refs = Counter()
    found, unsure = set(), {}
    for x in r["relations"]:
        if x["type"] not in ("refers-to", "says-it-replaces", "says-it-amends"):
            continue
        a = path[x["from"]]
        if not x.get("to"):
            unsure[a] = [path[c] for c in x["candidates"]]
            continue
        b = path[x["to"]]
        if x["type"] == "refers-to" and x["strength"] == "insufficient":
            unsure[a] = [b]
        elif x["type"] == "refers-to":
            refs["right" if (a, b) in want else "wrong"] += 1
            found.add((a, b))
        else:
            ok = files[a]["group"] == files[b]["group"] and files[a]["version"] > files[b]["version"]
            refs["replaces right" if ok else "replaces wrong"] += 1
    out["references"] = rate(refs["right"], refs["right"] + refs["wrong"]) | dict(existing=len(want), found=len(found & want), replaces=rate(refs["replaces right"], refs["replaces right"] + refs["replaces wrong"]), replaces_existing=sum(a["case"] == "declared" and a["version"] == 1 for a in files.values()))
    amb = Counter()
    for d in t["doubt"]:
        a, targets = d[0], d[1:]
        kind = "two documents fit" if len(targets) > 1 else "belongs to a stranger"
        decided = [b for b in targets if (a, b) in found]
        amb[kind + (": one was chosen" if decided else ": told as unclear" if set(unsure.get(a, [])) & set(targets) else ": nothing said")] += 1
    out["ambiguous_references"] = dict(amb)
    # Groups of ids.
    project = {frozenset(v) for v in t["projects"].values()}
    ids = Counter()
    for g in r.get("sharedIds", []):
        names = frozenset(path[i] for i in g["files"])
        what = f"{g['type']} / {(g.get('reading') or {}).get('what')} {(g.get('reading') or {}).get('strength')}"
        if g["type"] == "project":
            what += ": right" if names in project else ": wrong"
        elif g["type"] == "invoice":
            what += ": one supplier" if any(set(d[1:]) == set(names) for d in t["doubt"]) or any(names <= set(d) for d in t["doubt"]) else ": other"
        ids[what] += 1
    out["shared_ids"] = dict(ids) | dict(projects_existing=len(project))
    s = r["summary"]
    out["summary"] = dict(references=s["references"], versions=s["versions"], facts=r["factScan"], unread=dict(Counter(g["outcome"] for g in r["textScan"].get("gaps", []))))
    return out


# ---- pictures of documents

# What a picture shows, and what else is there.
SHOTS = ("page", "page", "half", "half", "few lines", "heading", "absent", "two versions", "changed since", "form", "form", "absent form")
PICTURES = dict(dev=96, held=300)


def shots(program, half):
    if not shutil.which("tesseract") or not shutil.which("pdftoppm"):
        sys.exit("needs tesseract and pdftoppm")
    from PIL import Image
    folder = WORK / f"linked-shots-{half}"
    shutil.rmtree(folder, ignore_errors=True)
    (folder / "f").mkdir(parents=True)
    (folder / "pdf").mkdir()
    kept = [k for k in sources(half) if sum(len(T.words(b)) for b in k[1]) > 230]
    r0 = random.Random("shots" + half)
    jobs, truth = [], {}

    def one(i):
        kind = SHOTS[i % len(SHOTS)]
        name, b = kept[i % len(kept)]
        r = random.Random(f"shot{half}{i}")
        docs = {}
        if "form" in kind:  # invoices of one supplier
            firm = f"{r.choice(T.LAST)} {r.choice(T.PLACE)} {r.choice(SUFFIX)}"
            terms = " ".join(T.words(" ".join(x for x in b if T.prose(x)))[:90])

            def invoice(n):
                rows = "\n".join(f"| {r.choice(T.THING)} | {r.randrange(1, 30)} | {T.money(r)} |" for _ in range(r.randrange(2, 7)))
                return f"# {firm}\n\n## Invoice\n\nInvoice number: {n}\n\nDate: {T.date(r)}\n\nBill to: {r.choice(T.LAST)} {r.choice(T.PLACE)}\n\n| Description | Quantity | Amount |\n|---|---|---|\n{rows}\n\nTotal: {T.money(r)}\n\n{terms}."
            first = r.randrange(1000, 9000)
            docs = {f"{i:03d}-{v}": invoice(f"INV-{first + v}") for v in range(7)}
        else:
            docs[f"{i:03d}-0"] = "\n\n".join(b)
            if kind in ("two versions", "changed since"):
                new = list(b)
                for j in r.sample(range(len(b)), max(1, len(b) // 8)):
                    new[j] = T.change_words(b[j], .5, r)
                docs[f"{i:03d}-1"] = "\n\n".join(new)
        shown = next(iter(docs))
        pdf = folder / "pdf" / (shown + ".pdf")
        try:
            T.write(docs[shown], pdf)
        except (ValueError, AssertionError):
            return  # could not be printed
        for n, text in docs.items():
            if n == shown and kind in ("absent", "changed since", "absent form"):
                continue
            T.write(text, folder / "f" / f"{n}.{r.choice(['docx', 'odt', 'txt', 'md', 'html'])}")
        stem = folder / "f" / f"{i:03d}-shot"
        T.run("pdftoppm", "-png", "-r", "150", "-l", "1", "-singlefile", "-gray", str(pdf), str(stem))
        picture = Path(str(stem) + ".png")
        im = Image.open(picture)
        w, h = im.size
        top, bottom = {"half": (.2, .65), "few lines": (.3, .36), "heading": (0, .11)}.get(kind, (0, 1))
        im.crop((0, int(h * top), w, int(h * bottom))).save(picture)
        truth[picture.name] = kind, shown
    with ThreadPoolExecutor(T.WORKERS) as pool:
        list(pool.map(one, range(PICTURES[half])))
    journal = folder / "journal"
    subprocess.run([program, "analyze", "--quiet", "--profile", "fast", "--workers", "10", "--journal", str(journal), "--report", str(folder / "analyze.json"), "."], cwd=folder / "f", capture_output=True, check=False)
    r = tool(program, folder / "f", "--journal", str(journal))
    said = {}
    for x in r["relations"]:
        q = x.get("reading") or {}
        if q.get("what") not in ("picture-of", "unclear", "converted", "revised", "other-document"):
            continue
        for a, b in ((x["from"], x.get("to")), (x.get("to"), x["from"])):
            if a and b and r["path"][a].endswith(".png"):
                said.setdefault(r["path"][a], []).append((q["what"], r["path"][b].split(".")[0]))
    out = defaultdict(Counter)
    for name, (kind, shown) in truth.items():
        got = said.get(name, [])
        named = [d for w, d in got if w == "picture-of"]
        if any(w not in ("picture-of", "unclear") for w, _ in got):
            out[kind]["read as something else"] += 1
        elif named == [shown]:
            out[kind]["right"] += 1
        elif named and kind == "changed since":
            out[kind]["named the later version"] += 1
        elif named:
            out[kind]["wrong"] += 1
        else:
            out[kind]["unclear" if got else "nothing said"] += 1
    total = sum(out.values(), Counter())
    wrong = total["wrong"] + total["read as something else"] + total["named the later version"]
    result = dict(pictures=len(truth), recognised=r["textScan"].get("recognised", 0), kinds={k: dict(v) for k, v in sorted(out.items())}, picture_of=rate(total["right"], total["right"] + wrong))
    shutil.rmtree(folder)
    return result


# ---- documents of texts.py


def old(program):
    folder, truth, counts = T.corpus("dev")
    r = tool(program, folder)
    return T.score(r, truth)


if __name__ == "__main__":
    what = sys.argv[1] if len(sys.argv) > 1 else ""
    if len(sys.argv) > 2:
        PROGRAM = str(Path(sys.argv[2]).resolve())
    else:
        PROGRAM = str(WORK / "recovername-linked")
        WORK.mkdir(exist_ok=True)
        subprocess.run(["go", "build", "-o", PROGRAM, "./cmd/recovername"], cwd=ROOT, check=True)
    T.PRINTERS = ProcessPoolExecutor(T.WORKERS, mp_context=multiprocessing.get_context("spawn"))
    if what in ("dev", "held"):
        result = made(PROGRAM, what)
    elif what.startswith("ietf-"):
        result = ietf(PROGRAM, what[5:])
    elif what.startswith("shots-"):
        result = shots(PROGRAM, what[6:])
    elif what == "old-dev":
        result = old(PROGRAM)
    else:
        sys.exit(__doc__)
    print(json.dumps(result, indent=1))
