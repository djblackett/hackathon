"""Measures `relate --text` on documents made from real ones, with known truth.

    python3 -P evaluation/relate/texts.py dev  [program]   # used while building
    python3 -P evaluation/relate/texts.py held [program]   # reported
    python3 -P evaluation/relate/texts.py npm  [program]   # real revisions and formats
    python3 -P evaluation/relate/texts.py history [program] # versions of the documents here
    python3 -P evaluation/relate/texts.py scans [program]  # pages recognised by Tesseract

Sources are manual pages and module documentation installed on this computer.
Every source goes to one half by its name, with everything made from it. Needs
pandoc and weasyprint; both run without network access to the documents.
Only counts are written, never names or contents.
"""

import hashlib
import json
import math
import multiprocessing
import os
import random
import re
import shutil
import subprocess
import sys
from collections import Counter, defaultdict
from concurrent.futures import ProcessPoolExecutor, ThreadPoolExecutor
from pathlib import Path

# Looking for programs in Windows folders takes seconds under WSL.
os.environ["PATH"] = os.pathsep.join(p for p in os.environ["PATH"].split(os.pathsep) if not p.startswith("/mnt/"))
ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-relate"
NODE = Path.home() / ".nvm/versions/node"
FORMATS = ["docx", "odt", "rtf", "html", "epub", "md", "txt", "pdf"]
WORKERS = 9
SOURCES = dict(dev=450, held=900)

# What is made from one source; the number is its share of the sources.
CASES = {
    "converted": 12, "reformatted": 1, "rewrapped": 1,                      # equal text
    "words-changed": 1, "value-changed": 1, "paragraphs-added": 1,          # revisions
    "paragraphs-removed": 1, "sections-moved": 1,
    "part": 1, "cut-off": 1,                                                # containment
    "noisy": 2,                                                             # like recognised text
    "quoted": 2, "same-title": 1, "notice": 1, "alone": 1,                  # nothing but a passage in common
}
EQUAL = ("converted", "reformatted", "rewrapped")
REVISED = ("words-changed", "value-changed", "paragraphs-added", "paragraphs-removed", "sections-moved")
PART = ("part", "cut-off")
FAMILIES = {"invoice": 0, "statement": 1, "form": 2, "contract": 3, "report": 4, "web-page": 5, "source-code": 6, "worksheet": 7}
SIZES = (2, 3, 6, 12, 40)


def digest(s):
    return hashlib.sha256(s.encode()).hexdigest()


def run(*args, text=None):
    return subprocess.run(args, input=text, capture_output=True, text=True, timeout=120).stdout


def blocks(md):
    """Paragraphs, headings, lists, tables and code of a Markdown text."""
    md = re.sub(r"!\[[^\]]*\]\([^)]*\)", "", md)       # nothing to fetch
    out, code = [], False
    for b in re.split(r"\n\s*\n", md):
        if code:
            out[-1] += "\n\n" + b
        elif b.strip() and not re.search(r"</?[a-zA-Z][^>]*>", b) or b.lstrip().startswith("```"):
            out.append(b.strip("\n"))
        else:
            continue
        code ^= b.count("```") % 2 == 1
    return out


def words(text):
    return re.findall(r"\w+", text.lower())


def sources(half):
    """Different real documents that share next to no text, checked here without
    the program under test."""
    paths = {}
    for section in "1578":
        for p in Path(f"/usr/share/man/man{section}").glob("*.gz"):
            if not p.exists():
                continue
            paths.setdefault(re.split(r"[-_.:0-9]", p.name)[0], []).append(p)
    cache = Path(run("go", "env", "GOMODCACHE").strip())
    for p in cache.glob("*/*/*/README.md"):
        paths.setdefault("/".join(p.relative_to(cache).parts[:2]), []).append(p)
    names = sorted((n for n in paths if int(digest(n)[-1], 16) % 2 == (half == "held")), key=digest)

    def load(name):
        p = max(sorted(paths[name]), key=lambda p: p.stat().st_size)
        if p.stat().st_size > 60000:
            return name, []
        if p.suffix == ".gz":
            return name, blocks(subprocess.run(f"zcat -- '{p}' | pandoc --sandbox -f man -t gfm --wrap=none", shell=True, capture_output=True, text=True).stdout)
        return name, blocks(p.read_text(errors="replace"))

    kept, seen, left_out = [], set(), 0
    with ThreadPoolExecutor(WORKERS) as pool:
        for name, b in pool.map(load, names[:SOURCES[half] * 3]):
            most, n, cut = random.Random(name).choice((200, 500, 1200, 3000)), 0, []
            for x in b:
                if n >= most:
                    break
                cut.append(x)
                n += len(words(x))
            if n < 120 or len(cut) < 5:
                continue
            w = words("\n".join(cut))
            runs = {" ".join(w[i:i + 8]) for i in range(len(w) - 7)}
            if len(runs & seen) > 4:
                left_out += 1
                continue
            seen |= runs
            kept.append((name, cut))
            if len(kept) == SOURCES[half]:
                break
    return kept, left_out


def refuse(url, *_, **__):
    raise ValueError("nothing is fetched")


def print_page(page, path):
    import weasyprint
    weasyprint.HTML(string=page, url_fetcher=refuse).write_pdf(path)


def without(x):
    if isinstance(x, list):
        return [without(y) for y in x if not (isinstance(y, dict) and y.get("t") in ("Image", "RawBlock", "RawInline"))]
    return {k: without(v) for k, v in x.items()} if isinstance(x, dict) else x


def write(md, path, width=72):
    ext = path.suffix[1:]
    path.parent.mkdir(exist_ok=True)
    # Pictures and raw markup could make a writer fetch something.
    tree = json.dumps(without(json.loads(run("pandoc", "--sandbox", "-f", "gfm", "-t", "json", text=md))))
    if ext == "md":
        path.write_text(run("pandoc", "--sandbox", "-f", "json", "-t", "gfm", "--wrap=none", text=tree))
    elif ext == "pdf":
        page = run("pandoc", "--sandbox", "-f", "json", "-t", "html", "-s", "--metadata", "title= ", text=tree)
        assert not re.search(r"<(img|link|iframe|object)|url\(|@import", page)
        page = page.replace("</style>", '@page { @bottom-center { content: counter(page) } } pre { white-space: pre-wrap } </style>')
        PRINTERS.submit(print_page, page, str(path)).result()
    else:
        extra = ["--metadata", "title=Document"] if ext == "epub" else []
        # These writers need files of pandoc itself, which its sandbox refuses.
        run("pandoc", "-f", "json", "-t", dict(txt="plain").get(ext, ext), "-s", *extra, f"--columns={width}", "-o", str(path), text=tree)
    assert path.stat().st_size > 0, path


def prose(b):
    return not re.match(r"\s*(```|\||#|[-*+] |\d+\. |>)", b) and len(words(b)) >= 12


def change_words(md, share, rng):
    pool = [w for w in re.findall(r"\b[a-z]{4,}\b", md)]
    return re.sub(r"\b[a-z]{4,}\b", lambda m: rng.choice(pool) if rng.random() < share else m[0], md)


def noisy(text, rng):
    """Errors of the kinds that recognition makes."""
    swap = {"e": "c", "l": "1", "o": "0", "m": "rn", "i": "l", "a": "o", "S": "5", "B": "8", "t": "f", "h": "b"}
    lines = []
    for line in text.splitlines():
        out = []
        for w in line.split(" "):
            if rng.random() < .006:
                continue
            out.append("".join(swap[c] if c in swap and rng.random() < .012 else c for c in w))
        lines.append(" ".join(out))
    for _ in range(len(lines) // 40):
        i = rng.randrange(len(lines) - 1)
        lines[i], lines[i + 1] = lines[i + 1], lines[i]
    return "\n".join(lines)


FIRST = "Ada Ben Cleo Dana Emil Farah Gus Hana Ivo June Kofi Lena Milo Nora Omar Pia Quinn Rosa Sven Tara".split()
LAST = "Abbott Brandt Castillo Dvorak Eriksen Fontaine Granger Hoffman Ibarra Jansen Kowalski Lindqvist Moreau Novak Okafor Petrov Quigley Rossi Sandoval Thornton".split()
PLACE = "Ashford Brookhaven Clearwater Dunmore Eastvale Fairmont Glenwood Harborview Inverness Kingsbury Lakeside Millbrook".split()
THING = "Copper elbow 22 mm|Site inspection|Paint, matt white|Delivery|Pressure valve|Labour, first fix|Oak panel|Sealant tube|Hire of scaffold|Replacement filter|Cable, per metre|Consulting hour|Wall bracket|Safety gloves|Waste removal".split("|")


def person(r):
    return f"{r.choice(FIRST)} {r.choice(LAST)}"


def date(r):
    return f"{r.randrange(1, 29)} {r.choice('January March April June August October December'.split())} {r.randrange(2015, 2027)}"


def money(r, most=9000):
    return f"{r.randrange(5, most):,}.{r.randrange(100):02d}"


def filled(kind, form, r):
    """One document of a form. form holds what all of its documents share."""
    firm, terms, seed = form["firm"], form["terms"], r
    if kind == "invoice":
        rows = "\n".join(f"| {r.choice(THING)} | {r.randrange(1, 30)} | {money(r, 400)} | {money(r)} |" for _ in range(r.randrange(2, 7)))
        return f"# {firm}\n\n{form['address']}\n\n## Invoice\n\nInvoice number: {form['code']}-{r.randrange(10000, 99999)}\n\nInvoice date: {date(r)}\n\nBill to: {person(r)}, {r.randrange(1, 200)} {r.choice(PLACE)} Road\n\n| Description | Quantity | Unit price | Amount |\n|---|---|---|---|\n{rows}\n\nSubtotal: {money(r)}\n\nTax 20 %: {money(r)}\n\nTotal due: {money(r)}\n\n## Terms\n\n{terms[0]}\n\n{terms[1]}\n\nPlease quote the invoice number with your payment. Account {form['account']}."
    if kind == "statement":
        rows = "\n".join(f"| {r.randrange(1, 29):02d} {r.choice(['Card payment', 'Transfer', 'Direct debit', 'Cash withdrawal', 'Fee'])} | {r.choice(PLACE)} | {money(r)} | {money(r, 30000)} |" for _ in range(r.randrange(6, 25)))
        return f"# {firm} Bank\n\nStatement of account\n\nAccount holder: {person(r)}\n\nAccount number: {r.randrange(10**7, 10**8)}\n\nPeriod: {date(r)} to {date(r)}\n\nOpening balance: {money(r)}\n\n| Date and type | Details | Amount | Balance |\n|---|---|---|---|\n{rows}\n\nClosing balance: {money(r)}\n\n{terms[0]}\n\n{terms[1]}\n\n{terms[2]}"
    if kind == "form":
        return f"# Application form {form['code']}\n\nIssued by the {firm} office. Fill in all sections in block letters.\n\n## Section 1: Applicant\n\nFull name: {person(r)}\n\nDate of birth: {date(r)}\n\nAddress: {r.randrange(1, 300)} {r.choice(PLACE)} Street\n\nReference number: {r.randrange(10**8, 10**9)}\n\n## Section 2: Details\n\n{terms[0]}\n\nAnswer: {r.choice(['yes', 'no'])}\n\n{terms[1]}\n\nAnswer: {r.choice(['yes', 'no'])}\n\nAmount claimed: {money(r)}\n\n## Section 3: Declaration\n\n{terms[2]}\n\nSigned: {person(r)}\n\nDate: {date(r)}"
    if kind == "contract":
        a, b = person(r), person(r)
        clauses = "\n\n".join(f"## {i + 1}. {form['heads'][i]}\n\n{t}" + (f" The fee is {money(r)}, payable by {b} before {date(r)}." if i == 2 else "") for i, t in enumerate(terms))
        return f"# Agreement\n\nThis agreement is made on {date(r)} between {a} of {r.choice(PLACE)} and {b} of {r.choice(PLACE)}.\n\n{clauses}\n\nSigned by {a} and {b}."
    if kind == "report":
        own = "\n\n".join(f"## {h}\n\n" + form["own"]() for h in form["heads"][:4])
        return f"# Monthly report\n\nPrepared by {person(r)} for {firm} on {date(r)}\n\n{terms[0]}\n\n{own}\n\n## Notes\n\n{terms[1]}"
    if kind == "web-page":
        return f"{' '.join(form['heads'])}\n\n{form['own']()}\n\n{form['own']()}\n\n{form['own']()}\n\n{terms[0]}\n\n{terms[1]}\n\nPage {r.randrange(1000, 99999)}, updated on {date(r)}. Copyright {firm}. All rights reserved."
    if kind == "source-code":
        name = f"{r.choice(LAST).lower()}_{r.choice(PLACE).lower()}"
        body = "\n".join(f"int {name}_{r.choice(THING).split()[0].lower().strip(',')}_{i}(int x) {{ return x * {r.randrange(999)}; }}" for i in range(r.randrange(8, 30)))
        return f"{terms[0]}\n\n{terms[1]}\n\nGenerated file, do not edit. Version {form['code']}.\n\n{body}"
    # worksheet
    rows = "\n".join(f"| {q} | {r.randrange(1, 100)} |" for q in form["questions"])
    return f"# Worksheet {form['code']}\n\nName: {person(r)}\n\nClass: {r.randrange(1, 9)}\n\nDate: {date(r)}\n\n{terms[0]}\n\n| Question | Answer |\n|---|---|\n{rows}\n\n{terms[1]}"


def make(half, folder):
    kept, left_out = sources(half)
    jobs, truth = [], {}
    rng = random.Random(half)
    # The last tenth gives paragraphs for forms, additions and quotations.
    spare = [b for _, c in kept[len(kept) * 9 // 10:] for b in c if prose(b)]
    rng.shuffle(spare)
    print(f"{len(kept)} sources, {left_out} left out, {len(spare)} spare paragraphs", file=sys.stderr)
    pool_of_own = spare[:200]
    del spare[:200]
    kept = kept[:len(kept) * 9 // 10]
    donor = lambda: spare.pop() if spare else sys.exit("too few spare paragraphs")
    used, texts = iter(range(10 ** 9)), {}

    def put(md, group, case, version, r, ext=None, width=72, **more):
        ext = ext or r.choice(FORMATS)
        if version and texts.get(group) == digest(md):
            version = 0  # chance changed nothing
        texts.setdefault(group, digest(md))
        name = f"{r.randrange(16 ** 2):02x}/{r.randrange(16 ** 8):08x}{next(used)}.{ext}"
        truth[name] = dict(group=group, case=case, version=version, ext=ext, words=len(words(md)), **more)
        jobs.append((md, folder / name, width))

    wanted = [c for c, n in CASES.items() for _ in range(n)]
    notice = donor() + " " + donor() + " " + donor()
    for i, (name, b) in enumerate(kept):
        r = random.Random(name)
        case, md = wanted[i % len(wanted)], "\n\n".join(b)
        two = r.sample(FORMATS, 2)
        if case == "converted":
            for ext in two:
                put(md, i, case, 0, r, ext)
        elif case == "reformatted":
            plain = [k for k, x in enumerate(b) if prose(x)]
            other = list(b)
            for k in plain[::3]:
                other[k] = "**" + other[k].replace("*", "") + "**" if "`" not in other[k] and "_" not in other[k] else other[k]
            put(md, i, case, 0, r)
            put("\n\n".join(re.sub(r"^#", "##", x) for x in other), i, case, 0, r)
        elif case == "rewrapped":
            put(md, i, case, 0, r, "txt")
            put(md, i, case, 0, r, "txt", 50)
        elif case == "words-changed":
            put(md, i, case, 0, r)
            put(change_words(md, r.uniform(.005, .04), r), i, case, 1, r)
        elif case == "value-changed":
            put(md + "\n\nThe limit is 4,250 from 3 March 2021.", i, case, 0, r)
            put(md + "\n\nThe limit is 4,350 from 3 March 2021.", i, case, 1, r)
        elif case in ("paragraphs-added", "paragraphs-removed"):
            more = list(b)
            for _ in range(r.randrange(1, 4)):
                if case == "paragraphs-added":
                    more.insert(r.randrange(1, len(more) + 1), donor())
                elif len(more) > 4:
                    del more[r.randrange(1, len(more))]
            put(md, i, case, 0, r)
            put("\n\n".join(more), i, case, 1, r)
        elif case == "sections-moved":
            x, y = sorted(r.sample(range(1, len(b)), 2))
            put(md, i, case, 0, r)
            put("\n\n".join(b[:x] + b[y:] + b[x:y]), i, case, 1, r)
        elif case in PART:
            n = max(1, round(len(b) * r.uniform(.25, .7)))
            at = 0 if case == "cut-off" else r.randrange(0, len(b) - n + 1)
            put(md, i, case, 0, r)
            put("\n\n".join(b[at:at + n]), i, case, 1, r)
        elif case == "noisy":
            put(md, i, case, 0, r)
            put(noisy(run("pandoc", "--sandbox", "-f", "gfm", "-t", "plain", text=md), r), i, case, 1, r, "txt")
            jobs[-1] = (jobs[-1][0], jobs[-1][1], 0)
        elif case == "quoted":
            q = donor() + " " + donor()
            half_of = len(b) // 2
            put("\n\n".join(b[:half_of] + [q]), i, case, 0, r, quote=i)
            put("\n\n".join([q] + b[half_of:]), -i - 1, case, 0, r, quote=i)
        elif case == "same-title":
            half_of, title = len(b) // 2, "# Annual Report 2024 of the Regional Office"
            heads = ["## Introduction and Summary of Results", "## Outlook for the Coming Year"]
            for g, part in ((i, b[:half_of]), (-i - 1, b[half_of:])):
                put("\n\n".join([title, heads[0]] + part + [heads[1]]), g, case, 0, r, quote=i)
        elif case == "notice":
            put(md + "\n\n" + notice, i, case, 0, r, quote="notice")
        else:
            put(md, i, case, 0, r)

    g = 10 ** 6
    for kind in FAMILIES:
        for size in SIZES:
            r = random.Random(f"{half}{kind}{size}")
            own = r.sample(pool_of_own, 30)
            form = dict(firm=f"{r.choice(LAST)} & {r.choice(LAST)}", address=f"{r.randrange(1, 99)} {r.choice(PLACE)} Avenue", code=f"{r.choice('ABCDEFG')}{r.randrange(100, 999)}", account=r.randrange(10 ** 9, 10 ** 10),
                        terms=[donor() for _ in range(r.randrange(8, 14) if kind == "contract" else 3)],
                        heads=[" ".join(w.capitalize() for w in r.sample(re.findall(r"\b[a-z]{5,9}\b", " ".join(own)), 2)) for _ in range(14)],
                        questions=[f"{r.choice(['Add', 'Subtract', 'Multiply'])} {r.randrange(99)} and {r.randrange(99)}" for _ in range(20)],
                        own=lambda r=r, own=own: change_words(r.choice(own), .8, r) + " " + change_words(r.choice(own), .8, r))
            exts = r.sample(FORMATS, r.choice((1, 1, 3)))
            family = f"{kind}-{size}"
            for n in range(size):
                g += 1
                md = filled(kind, form, r)
                put(md, g, "form", 0, r, r.choice(exts), family=family)
                if n == 0 and size > 3:  # the same document in another format
                    put(md, g, "form-converted", 0, r, r.choice([e for e in FORMATS if e not in exts]), family=family)
                if n == 1 and size > 3:  # a correction of one number
                    numbers = list(re.finditer(r"\d{2,}", md))
                    m = numbers[len(numbers) // 2]
                    put(md[:m.start()] + str(int(m[0]) + 1).zfill(len(m[0])) + md[m.end():], g, "form-corrected", 1, r, family=family)

    def one(job):
        md, path, width = job
        if width == 0:
            path.parent.mkdir(exist_ok=True)
            path.write_text(md)
        else:
            write(md, path, width)
    with ThreadPoolExecutor(WORKERS) as pool:
        for i, _ in enumerate(pool.map(one, jobs)):
            if i % 200 == 199:
                print(i + 1, "of", len(jobs), file=sys.stderr, flush=True)
    return truth, dict(sources=len(kept), left_out_as_related=left_out)


def corpus(half):
    """Made once; the recipe is part of the name."""
    recipe = digest(Path(__file__).read_text().split("def corpus")[0])[:10]
    folder = WORK / f"texts-{half}-{recipe}"
    about = folder.with_suffix(".json")
    if not about.exists():
        for old in WORK.glob(f"texts-{half}-*"):
            shutil.rmtree(old) if old.is_dir() else old.unlink()
        folder.mkdir(parents=True)
        truth, counts = make(half, folder)
        about.write_text(json.dumps(dict(truth=truth, counts=counts)))
    got = json.loads(about.read_text())
    return folder, got["truth"], got["counts"]


def tool(program, folder, *more):
    out = WORK / f"texts-report-{os.getpid()}.json"
    out.unlink(missing_ok=True)
    p = subprocess.run([program, "relate", "--text", "--quiet", "--workers", "14", "--report", str(out), *more, "."], cwd=folder, capture_output=True, text=True)
    if p.returncode not in (0, 3):
        sys.exit(p.stderr)
    report = json.loads(out.read_text())
    out.unlink()
    return report


def upper(wrong, n):
    """Upper end of a one-sided 95 % interval (Clopper-Pearson)."""
    if n == 0 or wrong == n:
        return 1.0
    lo, hi = wrong / n, 1.0
    for _ in range(60):
        p = (lo + hi) / 2
        if sum(math.comb(n, k) * p ** k * (1 - p) ** (n - k) for k in range(wrong + 1)) > .05:
            lo = p
        else:
            hi = p
    return round(hi, 4)


def label(a, b):
    """What is true about two files."""
    if a["group"] == b["group"]:
        if a["version"] == b["version"]:
            return "equal"
        case = a["case"] if a["case"] != "form" else b["case"]
        case = "form-corrected" if "form" in case else case
        if case.startswith("paragraphs-"):
            return "paragraphs"
        return "revised" if case in REVISED or case == "form-corrected" else "part" if case in PART else "noisy"
    if a.get("family") and a.get("family") == b.get("family"):
        # Only notices and menus are the same in these; the rest is free text.
        return "frame" if a["family"].split("-")[0] in ("web", "source", "report") else "template"
    if a.get("quote") is not None and a.get("quote") == b.get("quote"):
        return "passage"
    return "unrelated"


# A text with paragraphs taken out is a version, and is contained in the other.
RIGHT = {"converted": ("equal",), "revised": ("revised", "paragraphs", "noisy"), "part-of": ("part", "paragraphs"), "same-template": ("template", "frame"), "quotation": ("passage", "frame")}


def score(report, truth):
    path = {f["id"]: os.path.normpath(f["path"]) for f in report["files"]}
    T = lambda i: truth[path[i]]
    out = dict(files=len(truth), seconds=report.get("millis", 0) / 1000, complete=report["complete"], incomplete=report.get("incomplete", []))
    out["reading"] = dict(Counter(f"{T(g['file'])['ext']}: {g['outcome']}, {g.get('why', '')}" for g in report["textScan"].get("gaps", [])))
    found = {}
    pair = lambda a, b: tuple(sorted((path[a], path[b])))
    group = {}
    equal = Counter()
    for g in report.get("texts", []):
        kinds = {(T(i)["group"], T(i)["version"]) for i in g["files"]}
        equal["groups"] += 1
        equal["false_groups"] += len(kinds) > 1
        for i, a in enumerate(g["files"]):
            group[path[a]] = [path[x] for x in g["files"]]
            for b in g["files"][i + 1:]:
                found[pair(a, b)] = ("same-text", (g.get("reading") or {}).get("what"), (g.get("reading") or {}).get("strength"))
    readings = defaultdict(Counter)
    facts = Counter()
    direction = Counter()
    for x in report["relations"]:
        if x["type"] not in ("same-text", "text-within", "overlaps-text", "shares-passage"):
            continue
        r = x.get("reading") or {}
        found[pair(x["from"], x["to"])] = (x["type"], r.get("what"), r.get("strength"))
        facts[f"{x['type']} {x['strength']}"] += 1
        if x["type"] == "text-within" and label(T(x["from"]), T(x["to"])) == "part":
            direction["right" if T(x["from"])["version"] == 1 else "wrong"] += 1
    for (a, b), (kind, what, strength) in found.items():
        readings[f"{what} {strength}" if what else f"none ({kind})"][label(truth[a], truth[b])] += 1
    out["equal_text"] = dict(equal)
    out["facts"] = dict(facts)
    out["containment_direction"] = dict(direction)
    out["readings"] = {}
    for k, c in sorted(readings.items()):
        right = sum(c[x] for x in RIGHT.get(k.split()[0], ()))
        n = sum(c.values())
        out["readings"][k] = dict(pairs=n, truth=dict(c))
        if k.split()[0] in RIGHT:
            out["readings"][k] |= dict(right=right, precision=round(right / n, 4), wrong_upper_95=upper(n - right, n))
    # One text stands for its group, so relations are looked up through groups.
    family, merged = {}, Counter()
    for n, g in enumerate(report.get("templates", [])):
        members = [m for i in g["files"] for m in group.get(path[i], [path[i]])]
        kinds = {truth[m].get("family") or "none" for m in members}
        merged["groups"] += 1
        merged["with_another_family_or_document"] += len(kinds) > 1
        for m in members:
            family[m] = n
    out["template_groups"] = dict(merged)

    passages, holds = Counter(), defaultdict(set)
    for n, g in enumerate(report.get("passages", [])):
        members = [path[i] for i in g["files"]]
        passages["groups"] += 1
        # Right when one notice, quotation or form explains all members.
        kinds = Counter()
        for m in members:
            holds[m].add(n)
            kinds[str(truth[m].get("family") or truth[m].get("quote") or truth[m]["group"])] += 1
        passages["with_a_file_that_does_not_belong"] += len(kinds) > 1
    out["passages"] = dict(passages)

    def seen(a, b):
        for x in group.get(a, [a]):
            for y in group.get(b, [b]):
                if f := found.get(tuple(sorted((x, y)))):
                    return f
        if a in family and family.get(b) == family[a]:
            return ("group", "same-template", "possible")
        for x in group.get(a, [a]):
            for y in group.get(b, [b]):
                if holds[x] & holds[y]:
                    return ("passage", "passage-group", "possible")
    by_group = defaultdict(list)
    for name, t in truth.items():
        by_group[t["group"]].append(name)
    recall = defaultdict(Counter)
    for names in by_group.values():
        for i, a in enumerate(names):
            for b in names[i + 1:]:
                ta, tb = truth[a], truth[b]
                case = next((c for c in (ta["case"], tb["case"]) if c != "form"), "form")
                f = seen(a, b)
                recall[case][f"{f[0]} / {f[1]}" if f else "not found"] += 1
    families = defaultdict(list)
    for name, t in truth.items():
        if t.get("family") and t["case"] == "form":
            families[t["family"]].append(name)
    for f, names in families.items():
        for i, a in enumerate(names):
            for b in names[i + 1:]:
                got = seen(a, b)
                recall["family " + f.rsplit("-", 1)[0]][got[1] or got[0] if got else "not found"] += 1
    quotes = defaultdict(list)
    for name, t in truth.items():
        if t.get("quote") is not None:
            quotes[t["case"], t["quote"]].append(name)
    for (case, _), names in quotes.items():
        for i, a in enumerate(names):
            for b in names[i + 1:]:
                got = seen(a, b)
                recall["between documents: " + case][got[1] or got[0] if got else "not found"] += 1
    out["by_case"] = {k: dict(v) for k, v in sorted(recall.items())}
    s = report["summary"]["texts"]
    out["compared"] = {k: s.get(k, 0) for k in ("compared", "pairs", "crowded", "common")}
    return out


def natural(folder, truth):
    """Scores real files. The truth names the document a file is a version of."""
    report = tool(PROGRAM, folder)
    path = {f["id"]: os.path.normpath(f["path"]) for f in report["files"]}
    doc = lambda i: truth[path[i]]
    out = dict(files=len(truth), documents=len(set(truth.values())), complete=report["complete"], incomplete=report.get("incomplete", []))
    readings = defaultdict(Counter)
    for g in report.get("texts", []):
        what = "equal text / " + (g.get("reading") or {}).get("what", "none")
        readings[what]["groups"] += 1
        readings[what]["groups with several documents"] += len({doc(i) for i in g["files"]}) > 1
    for x in report["relations"]:
        if x["type"] in ("same-text", "text-within", "overlaps-text", "shares-passage"):
            readings[x["type"] + " / " + (x.get("reading") or {}).get("what", "none")]["same document" if doc(x["from"]) == doc(x["to"]) else "other document"] += 1
    out["pairs"] = {k: dict(v) for k, v in sorted(readings.items())}
    out["template_groups"] = dict(groups=len(report.get("templates", [])), of_one_document=sum(len({doc(i) for i in g["files"]}) == 1 for g in report.get("templates", [])))
    out["passages"] = len(report.get("passages", []))
    shutil.rmtree(folder)
    return out


def history():
    """Every version of the Markdown files of this repository."""
    folder = WORK / "texts-history"
    shutil.rmtree(folder, ignore_errors=True)
    folder.mkdir(parents=True)
    truth, seen = {}, set()
    git = lambda *a: subprocess.run(["git", *a], cwd=ROOT, capture_output=True, text=True).stdout
    for p in git("ls-files", "*.md").splitlines():
        for commit in git("log", "--format=%H", "--", p).split():
            text = git("show", f"{commit}:{p}")
            if text and digest(text) not in seen:
                seen.add(digest(text))
                name = f"{len(truth):04d}.md"
                (folder / name).write_text(text)
                truth[name] = p
    return natural(folder, truth)


def npm():
    """Documents of five releases of npm, as Markdown and as web pages."""
    folder = WORK / "texts-npm"
    shutil.rmtree(folder, ignore_errors=True)
    folder.mkdir(parents=True)
    truth = {}
    for release in NODE.iterdir():
        docs = release / "lib/node_modules/npm/docs"
        for p in sorted(docs.rglob("*.md")) + sorted(docs.rglob("*.html")):
            name = f"{len(truth):05d}{p.suffix}"
            shutil.copyfile(p, folder / name)
            truth[name] = p.stem
    return natural(folder, truth)


def scans():
    """Pages of held-out documents, drawn as pictures and read by Tesseract
    through `analyze`, against the documents themselves."""
    source, truth, _ = corpus("held")
    folder = WORK / "texts-scans"
    shutil.rmtree(folder, ignore_errors=True)
    folder.mkdir(parents=True)
    pdf = [n for n in sorted(truth) if n.endswith(".pdf")]
    plain = [n for n in pdf if truth[n]["case"] in ("converted", "part")][:60]
    forms = [n for n in pdf if truth[n]["case"] == "form"][:30]
    made = {}

    def draw(job):
        i, n = job
        stem = folder / f"{i:03d}"
        run("pdftoppm", "-png", "-r", "150", "-l", "1", "-singlefile", "-gray", str(source / n), str(stem))
        return f"{i:03d}.png", n
    with ThreadPoolExecutor(8) as pool:
        made = dict(pool.map(draw, enumerate(plain + forms)))
    documents = {}
    for i, n in enumerate(plain + forms):
        name = f"d{i:03d}.pdf"
        shutil.copyfile(source / n, folder / name)
        documents[name] = n
    journal = WORK / "texts-scans.journal"
    journal.unlink(missing_ok=True)
    if not shutil.which("tesseract"):
        sys.exit("Tesseract is not on the PATH")
    subprocess.run([PROGRAM, "analyze", "--quiet", "--profile", "fast", "--workers", "8", "--journal", str(journal), "--report", str(WORK / "texts-scans.json"), "."], cwd=folder, capture_output=True, check=False)
    (WORK / "texts-scans.json").unlink(missing_ok=True)
    report = tool(PROGRAM, folder, "--journal", str(journal))
    journal.unlink()
    path = {f["id"]: os.path.normpath(f["path"]) for f in report["files"]}
    all_names = made | documents
    count, hit = defaultdict(Counter), {}
    pairs = [(x["from"], x["to"], x["type"], x["strength"], (x.get("reading") or {}).get("what", "none")) for x in report["relations"] if x.get("to")]
    for a, b, kind, strength, what in pairs:
        a, b = path[a], path[b]
        if a.endswith(".pdf") and b.endswith(".pdf"):
            continue
        t = "same page" if all_names[a] == all_names[b] else label(truth[all_names[a]], truth[all_names[b]])
        count[f"{kind} {strength} / {what}"][t] += 1
        if t == "same page":
            hit[all_names[a]] = 1
    grouped = sum(any(path[i].endswith(".png") for i in g["files"]) for g in report.get("texts", []))
    out = dict(pictures=len(made), recognised=report["textScan"].get("recognised", 0), found_with_their_document=dict(plain=sum(n in hit for n in plain), of=len(plain), forms=sum(n in hit for n in forms), of_forms=len(forms)),
               pairs={k: dict(v) for k, v in sorted(count.items())}, called_equal_and_proven=grouped, template_groups=len(report.get("templates", [])))
    shutil.rmtree(folder)
    return out


if __name__ == "__main__":
    # A forked worker would keep pipes to other programs open.
    PRINTERS = ProcessPoolExecutor(WORKERS, mp_context=multiprocessing.get_context("spawn"))
    what = sys.argv[1] if len(sys.argv) > 1 else ""
    if what not in ("dev", "held", "npm", "history", "scans"):
        sys.exit(__doc__)
    if len(sys.argv) > 2:
        PROGRAM = str(Path(sys.argv[2]).resolve())
    else:
        PROGRAM = str(WORK / "recovername-texts")
        WORK.mkdir(exist_ok=True)
        subprocess.run(["go", "build", "-o", PROGRAM, "./cmd/recovername"], cwd=ROOT, check=True)
    if what in ("npm", "history", "scans"):
        result = dict(npm=npm, history=history, scans=scans)[what]()
    else:
        folder, truth, counts = corpus(what)
        result = counts | score(tool(PROGRAM, folder), truth)
    print(json.dumps(result, indent=1))
