"""Build the private OCR workspace for M4b.1.

    PY=.m3-ocr/venv/bin/python
    $PY -P evaluation/ocr/corpus.py lock    # choose files again and rewrite public.json
    $PY -P evaluation/ocr/corpus.py fetch   # about 160 MB, hash-checked
    $PY -P evaluation/ocr/corpus.py build   # offline

Everything is written below .m3-ocr/, which Git and Docker ignore. Nothing from
a public dataset is committed. Each source file belongs to one split, and every
picture or PDF derived from it stays in that split:

    tune  used to choose thresholds, preprocessing and rules
    held  used once, for the reported numbers

Origins are `annotated` (people transcribed it), `derived` (altered from an
annotated file), `rendered` (real document, text taken from its native layer)
and `generated` (drawn here).
"""

import csv
import hashlib
import io
import json
import os
import random
import sys
import urllib.request
import zipfile
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
ROOT = REPO / ".m3-ocr"
DATA = ROOT / "data"
LOCK = HERE / "public.json"
SEED = 41001
os.umask(0o077)

SROIE = "https://raw.githubusercontent.com/zzzDavid/ICDAR-2019-SROIE/27be4271b251c256f695acbade9a801bffe85994/data/"
ARCHIVES = {
    "funsd.zip": "https://guillaumejaume.github.io/FUNSD/dataset.zip",
    "xfund-fr.val.zip": "https://github.com/doc-analysis/XFUND/releases/download/v1.0/fr.val.zip",
    "xfund-fr.val.json": "https://github.com/doc-analysis/XFUND/releases/download/v1.0/fr.val.json",
    "textocr.val.json": "https://dl.fbaipublicfiles.com/textvqa/data/textocr/TextOCR_0.1_val.json",
    "cocotext.v2.zip": "https://github.com/bgshih/cocotext/releases/download/dl/cocotext.v2.zip",
}
TERMS = {
    "FUNSD": "Non-commercial research and education (guillaumejaume.github.io/FUNSD/work)",
    "XFUND": "CC BY-NC-SA 4.0 (github.com/doc-analysis/XFUND)",
    "SROIE": "ICDAR 2019 challenge data, republished as CC BY 4.0 by some mirrors; treated as evaluation only",
    "TextOCR": "Annotations CC BY 4.0; Open Images pictures CC BY 2.0",
    "COCO-Text": "Annotations CC BY 4.0; pictures under their Flickr terms",
}


def digest(b):
    return hashlib.sha256(b).hexdigest()


def get(url, limit=80 << 20):
    with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "ocr-evaluation"}), timeout=90) as f:
        data = f.read(limit + 1)
    if len(data) > limit:
        raise SystemExit("too large: " + url)
    return data


def coco():
    with zipfile.ZipFile(DATA / "cocotext.v2.zip") as z:
        return json.loads(z.read("cocotext.v2.json"))


def choose():
    """Pick single files from the large collections with a fixed seed."""
    rng = random.Random(SEED)
    out = []
    for i in sorted(rng.sample(range(626), 45)):
        for part, ext in (("img", "jpg"), ("box", "csv"), ("key", "json")):
            out.append(dict(source="SROIE", name=f"sroie/{i:03}.{ext}", url=f"{SROIE}{part}/{i:03}.{ext}"))
    t = json.loads((DATA / "textocr.val.json").read_text())
    for i in sorted(rng.sample(sorted(t["imgs"]), 90)):
        out.append(dict(source="TextOCR", name=f"textocr/{i}.jpg", url=f"https://open-images-dataset.s3.amazonaws.com/{t['imgs'][i]['file_name']}"))
    c = coco()
    empty = sorted(int(i) for i, a in c["imgToAnns"].items() if not a)
    for i in sorted(rng.sample(empty, 90)):
        name = c["imgs"][str(i)]["file_name"]
        out.append(dict(source="COCO-Text", name=f"coco/{i}.jpg", url=f"http://images.cocodataset.org/train2014/{name}"))
    return out


def lock():
    DATA.mkdir(parents=True, exist_ok=True)
    rows = [dict(source=n.split(".")[0], name=n, url=u) for n, u in ARCHIVES.items()]
    fetch(rows, check=False)
    rows += choose()
    fetch(rows, check=False)
    for r in rows:
        b = (DATA / r["name"]).read_bytes()
        r.update(sha256=digest(b), size=len(b))
    LOCK.write_text(json.dumps(dict(seed=SEED, terms=TERMS, files=rows), indent=1) + "\n")


def fetch(rows=None, check=True):
    rows = rows or json.loads(LOCK.read_text())["files"]

    def one(r):
        path = DATA / r["name"]
        if path.exists() and (not check or digest(path.read_bytes()) == r["sha256"]):
            return
        data = get(r["url"])
        if check and digest(data) != r["sha256"]:
            raise SystemExit("download does not match the lock: " + r["name"])
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)

    with ThreadPoolExecutor(12) as pool:
        list(pool.map(one, rows))


# --- drawing -----------------------------------------------------------------

FONTS = {
    "sans": ("/usr/share/fonts/truetype/liberation/LiberationSans-Regular.ttf", "/usr/share/fonts/truetype/liberation/LiberationSans-Bold.ttf"),
    "serif": ("/usr/share/fonts/truetype/liberation/LiberationSerif-Regular.ttf", "/usr/share/fonts/truetype/liberation/LiberationSerif-Bold.ttf"),
    "ui": ("/usr/share/fonts/truetype/dejavu/DejaVuSans.ttf", "/usr/share/fonts/truetype/dejavu/DejaVuSans-Bold.ttf"),
}
EN = """The committee reviewed the drainage survey and approved the revised schedule for the northern orchard.
Contractors will replace the damaged pump before the end of the season and report weekly progress.
Residents asked for better lighting near the harbour entrance and a safer crossing beside the school.
The treasurer explained that spending remained below the forecast because two projects started late.
Volunteers catalogued ninety photographs and returned the original albums to the regional archive.
A second inspection found no corrosion on the bridge supports and recommended routine maintenance.
Members agreed to publish the results online and to invite comments until the final hearing.""".split("\n")
FR = """Le comité a examiné l'étude de drainage et approuvé le calendrier révisé pour le verger du nord.
Les entrepreneurs remplaceront la pompe endommagée avant la fin de la saison et feront rapport chaque semaine.
Les résidents ont demandé un meilleur éclairage près de l'entrée du port et une traversée plus sûre.
Le trésorier a expliqué que les dépenses étaient inférieures aux prévisions en raison de retards.
Des bénévoles ont répertorié quatre-vingt-dix photographies et rendu les albums aux archives régionales.
Une deuxième inspection n'a révélé aucune corrosion et recommande un entretien régulier du pont.
Les membres ont convenu de publier les résultats en ligne et de recueillir les commentaires.""".split("\n")
TITLES_EN = """Harbour Lighting Renewal Plan|Orchard Drainage Survey Results|Coastal Bridge Inspection Summary|Regional Archive Digitisation Proposal
Winter Road Maintenance Strategy|Community Garden Water Budget|Lakeside School Crossing Study|Municipal Pump Station Upgrade
Heritage Photograph Cataloguing Guide|Ferry Terminal Accessibility Review|Riverbank Erosion Monitoring Programme|Public Library Expansion Options""".replace("\n", "|").split("|")
TITLES_FR = """Plan de renouvellement de l'éclairage portuaire|Résultats de l'étude de drainage du verger|Sommaire de l'inspection du pont côtier
Proposition de numérisation des archives régionales|Stratégie d'entretien hivernal des routes|Étude sur la traversée scolaire du lac""".replace("\n", "|").split("|")


class Page:
    """A drawing that remembers every word and where it is."""

    def __init__(self, size, ground=(255, 255, 255)):
        from PIL import Image, ImageDraw

        self.im = Image.new("RGB", size, ground)
        self.d = ImageDraw.Draw(self.im)
        self.words, self.titles = [], []

    def text(self, xy, text, size, face="sans", bold=False, fill=(0, 0, 0), title=False):
        from PIL import ImageFont

        font = ImageFont.truetype(FONTS[face][bold], size)
        x, y = xy
        for word in text.split():
            self.d.text((x, y), word, fill=fill, font=font)
            self.words.append(dict(text=word, box=[round(v) for v in self.d.textbbox((x, y), word, font=font)]))
            x += self.d.textlength(word + " ", font=font)
        if title:
            self.titles.append(text)

    def wrap(self, xy, text, size, width, **style):
        from PIL import ImageFont

        font = ImageFont.truetype(FONTS[style.get("face", "sans")][style.get("bold", False)], size)
        x, y = xy
        line = []
        for word in text.split() + [None]:
            if word is None or line and self.d.textlength(" ".join(line + [word]), font=font) > width:
                self.text((x, y), " ".join(line), size, **style)
                y += int(size * 1.35)
                line = []
            line.append(word)
        return y


def document(rng, french=False, mixed=False, title=None):
    title = title or rng.choice(TITLES_FR if french else TITLES_EN)
    face = rng.choice(["sans", "serif"])
    p = Page((1240, 1754))
    y = p.wrap((130, 150), title, 46, 980, face=face, bold=True)
    p.titles = [title]
    ref = f"{'Référence' if french else 'Reference'}: {rng.choice('ABCDEFGH')}{rng.choice('KLMNPR')}-{rng.randrange(1000, 9999)}"
    date = f"20{rng.randrange(10, 26)}-{rng.randrange(1, 13):02}-{rng.randrange(1, 29):02}"
    p.text((130, y + 10), ref, 24, face)
    p.text((130, y + 46), "Date: " + date, 24, face)
    y += 120
    lines = (FR if french else EN) if not mixed else [s for pair in zip(EN, FR) for s in pair]
    while y < 1540:
        y = p.wrap((130, y), " ".join(rng.sample(lines, 3)), 24, 980, face=face) + 26
    return p, dict(title=title, reference=ref.split()[-1], date=date)


def screenshot(rng, french=False):
    w, h = rng.choice([(1366, 768), (1920, 1080), (1600, 900), (1080, 2340)])
    dark = rng.random() < 0.5
    ground, panel, ink, dim = ((24, 26, 30), (40, 44, 52), (226, 228, 232), (150, 156, 166)) if dark else ((250, 250, 252), (228, 232, 238), (28, 30, 34), (105, 110, 120))
    p = Page((w, h), ground)
    u = max(13, min(w, h) // 58)
    side = 0 if h > w else w // 6
    p.d.rectangle((0, 0, w, 3 * u), fill=panel)
    p.d.rectangle((0, 3 * u, side, h), fill=panel)
    menu = "Accueil Fichiers Rapports Paramètres Aide" if french else "Home Files Reports Settings Help"
    p.text((u, u), menu, u, "ui", fill=dim)
    title = rng.choice(TITLES_FR if french else TITLES_EN)
    y = p.wrap((side + 2 * u, 5 * u), title, int(1.9 * u), w - side - 4 * u, face="ui", bold=True, fill=ink) + u
    p.titles = [title]
    for i, item in enumerate(("Boîte de réception|Brouillons|Archives|Corbeille" if french else "Inbox|Drafts|Archive|Trash").split("|")):
        if side:
            p.text((u, 5 * u + i * 2 * u), item, u, "ui", fill=dim)
    while y < h - 8 * u:
        y = p.wrap((side + 2 * u, y), rng.choice(FR if french else EN), u, min(w - side - 4 * u, 62 * u), face="ui", fill=ink) + u
    p.d.rounded_rectangle((side + 2 * u, h - 4 * u, side + 12 * u, h - 2 * u), radius=6, fill=(40, 110, 220))
    p.text((side + 3 * u, h - int(3.6 * u)), "Enregistrer" if french else "Save changes", u, "ui", fill=(255, 255, 255))
    return p, dict(title=title)


# --- building ----------------------------------------------------------------


def move(words, f):
    """Map word boxes through a point transform."""
    out = []
    for w in words:
        x0, y0, x1, y1 = w["box"]
        pts = [f(x, y) for x, y in ((x0, y0), (x1, y0), (x1, y1), (x0, y1))]
        out.append(dict(w, box=[round(min(p[0] for p in pts)), round(min(p[1] for p in pts)), round(max(p[0] for p in pts)), round(max(p[1] for p in pts))]))
    return out


def alterations(im, rng):
    """Name, picture, point transform. One controlled change at a time."""
    import math

    from PIL import Image, ImageChops, ImageEnhance, ImageFilter, ImageOps

    im = im.convert("L")
    w, h = im.size
    same = lambda x, y: (x, y)
    yield "rot90", im.transpose(Image.ROTATE_90), lambda x, y: (y, w - x)
    yield "rot180", im.transpose(Image.ROTATE_180), lambda x, y: (w - x, h - y)
    yield "rot270", im.transpose(Image.ROTATE_270), lambda x, y: (h - y, x)
    for deg in (3, 8):
        a = math.radians(deg * rng.choice((-1, 1)))
        r = im.rotate(math.degrees(a), expand=True, fillcolor=255, resample=Image.BICUBIC)
        dx, dy = r.width / 2, r.height / 2
        yield f"skew{deg}", r, lambda x, y, a=a, dx=dx, dy=dy: ((x - w / 2) * math.cos(a) + (y - h / 2) * math.sin(a) + dx, -(x - w / 2) * math.sin(a) + (y - h / 2) * math.cos(a) + dy)
    yield "small", im.resize((w // 2, h // 2), Image.LANCZOS), lambda x, y: (x / 2, y / 2)
    yield "faint", im.point(lambda v: 170 + v * 40 // 255), same
    yield "blur", im.filter(ImageFilter.GaussianBlur(w / 700)), same
    noise = Image.frombytes("L", (w, h), rng.randbytes(w * h))
    salt = noise.point(lambda v: 255 if v > 247 else 0)
    pepper = noise.point(lambda v: 0 if v < 8 else 255)
    yield "speckle", ImageChops.darker(ImageChops.lighter(im, salt), pepper), same
    shade = Image.linear_gradient("L").resize((w, h)).point(lambda v: 70 + v * 185 // 255)
    yield "shadow", ImageChops.multiply(im, shade), same
    yield "dark", ImageOps.invert(im), same
    framed = ImageOps.expand(im, border=(w // 12, h // 14), fill=12)
    yield "border", framed, lambda x, y: (x + w // 12, y + h // 14)
    tiny = io.BytesIO()
    ImageEnhance.Contrast(im).enhance(0.8).save(tiny, "JPEG", quality=12)
    yield "jpeg12", Image.open(io.BytesIO(tiny.getvalue())), same


class Builder:
    def __init__(self):
        self.rows = []

    def add(self, group, name, data, split, origin, words=None, source=None, **extra):
        path = ROOT / "files" / group / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)
        row = dict(path=str(path.relative_to(ROOT)), group=group, split=split, origin=origin, source=source or name, sha256=digest(data), **extra)
        if words is not None:
            row["words"] = [dict(text=w["text"], box=w["box"]) for w in words]
        self.rows.append(row)
        return row


def encode(im, fmt="PNG", **kw):
    b = io.BytesIO()
    im.save(b, fmt, **kw)
    return b.getvalue()


def build():
    from PIL import Image

    rng = random.Random(SEED)
    b = Builder()
    sources = []  # (name, picture, words, split, facts), used for alterations and PDFs

    with zipfile.ZipFile(DATA / "funsd.zip") as z:
        names = sorted(n for n in z.namelist() if n.startswith("dataset/") and n.endswith(".png"))
        train, test = ([n for n in names if part in n] for part in ("training_data", "testing_data"))
        for split, chosen in (("tune", rng.sample(train, 25)), ("held", rng.sample(test, 45))):
            for n in chosen:
                form = json.loads(z.read(n.replace("images", "annotations").replace(".png", ".json")))["form"]
                words = [w for f in form for w in f["words"] if w["text"].strip()]
                stem = Path(n).stem
                headers = [f["text"] for f in form if f["label"] == "header"]
                data = z.read(n)
                b.add("form-en", stem + ".png", data, split, "annotated", words, source="funsd-" + stem, language="en", headings=headers)
                sources.append(("funsd-" + stem, Image.open(io.BytesIO(data)).convert("L"), words, split, dict(headings=headers)))

    docs = json.loads((DATA / "xfund-fr.val.json").read_text())["documents"]
    rng.shuffle(docs)
    with zipfile.ZipFile(DATA / "xfund-fr.val.zip") as z:
        for i, d in enumerate(docs):
            split = "tune" if i < 15 else "held"
            words = [w for f in d["document"] for w in f["words"] if w["text"].strip()]
            headers = [f["text"] for f in d["document"] if f["label"] == "header"]
            data = z.read(d["img"]["fname"])
            b.add("form-fr", d["img"]["fname"], data, split, "annotated", words, source="xfund-" + d["id"], language="fr", headings=headers)
            sources.append(("xfund-" + d["id"], Image.open(io.BytesIO(data)).convert("L"), words, split, dict(headings=headers)))

    for i, path in enumerate(sorted((DATA / "sroie").glob("*.jpg"))):
        words = []
        for row in csv.reader(path.with_suffix(".csv").read_text(errors="replace").splitlines(), quoting=csv.QUOTE_NONE):
            if len(row) >= 9:
                q = [int(v) for v in row[:8]]
                words.append(dict(text=",".join(row[8:]), box=[min(q[::2]), min(q[1::2]), max(q[::2]), max(q[1::2])]))
        key = json.loads(path.with_suffix(".json").read_text())
        b.add("receipt", path.name, path.read_bytes(), "tune" if i % 3 == 0 else "held", "annotated", words, source="sroie-" + path.stem, language="en",
              headings=[key.get("company", "")], date=key.get("date"))

    t = json.loads((DATA / "textocr.val.json").read_text())
    for i, path in enumerate(sorted((DATA / "textocr").glob("*.jpg"))):
        info, words = t["imgs"][path.stem], []
        with Image.open(path) as im:
            scale = im.width / info["width"]
        for a in t["imgToAnns"].get(path.stem, []):
            a = t["anns"][a]
            x, y, w, h = (v * scale for v in a["bbox"])
            if a["utf8_string"] != ".":  # the dataset's mark for illegible text
                words.append(dict(text=a["utf8_string"], box=[round(x), round(y), round(x + w), round(y + h)]))
        b.add("photo-text", path.name, path.read_bytes(), "tune" if i % 3 == 0 else "held", "annotated", words, source="textocr-" + path.stem, language="und")

    for i, path in enumerate(sorted((DATA / "coco").glob("*.jpg"))):
        b.add("photo-plain", path.name, path.read_bytes(), "tune" if i % 3 == 0 else "held", "annotated", [], source="coco-" + path.stem)

    for i in range(36):
        split, french = "tune" if i % 3 == 0 else "held", i % 4 == 1
        p, facts = screenshot(rng, french)
        b.add("screenshot", f"screen-{i:02}.png", encode(p.im), split, "generated", p.words, language="fr" if french else "en", headings=[facts["title"]])
    for i in range(24):
        split = "tune" if i % 3 == 0 else "held"
        language = ("en", "fr", "mixed")[i // 2 % 3]
        p, facts = document(rng, language == "fr", language == "mixed")
        b.add("document", f"page-{i:02}.png", encode(p.im.convert("L")), split, "generated", p.words, language=language,
              headings=[facts["title"]], date=facts["date"], reference=facts["reference"])
        sources.append((f"page-{i:02}", p.im.convert("L"), p.words, split, dict(headings=[facts["title"]])))

    for split, count in (("tune", 4), ("held", 7)):
        for kind in ("funsd", "xfund", "page"):
            for name, im, words, _, facts in [s for s in sources if s[0].startswith(kind) and s[3] == split][:count]:
                if im.width > 1700:
                    f = 1700 / im.width
                    words = move(words, lambda x, y: (x * f, y * f))
                    im = im.resize((1700, round(im.height * f)), Image.LANCZOS)
                for how, m, f in alterations(im, rng):
                    b.add("altered", f"{name}-{how}.png", encode(m), split, "derived", move(words, f), source=name, alteration=how, headings=facts["headings"])
                jpg = encode(im, "JPEG", quality=85)
                half = [w for w in words if w["box"][3] < im.height * 0.45]
                b.add("damaged", f"{name}-cut50.jpg", jpg[: len(jpg) // 2], split, "derived", half, source=name, alteration="cut50", headings=facts["headings"])

    # Private, unlabelled pictures from M3a and M4a: coverage only.
    m4a = REPO / ".m3-images" / "manifest.json"
    for r in json.loads(m4a.read_text()) if m4a.exists() else []:
        if r["origin"] == "independent":
            data = (m4a.parent / r["path"]).read_bytes()
            b.add("webp-m3a" if Path(r["path"]).name.startswith("m3a-") else "web", Path(r["path"]).name, data, "coverage", "unlabelled")

    pdfs(b, rng, sources)
    (ROOT / "manifest.json").write_text(json.dumps(b.rows))
    counts = {}
    for r in b.rows:
        counts.setdefault(r["group"], {}).setdefault(r["split"], 0)
        counts[r["group"]][r["split"]] += 1
    print(json.dumps(counts, indent=1))


# --- PDFs --------------------------------------------------------------------


def pdf(pages):
    """Each page is (picture or None, [(x, y, size, text)], hidden text or '')."""
    from reportlab.lib.utils import ImageReader
    from reportlab.pdfgen.canvas import Canvas

    out = io.BytesIO()
    c = Canvas(out, pagesize=(595, 842), invariant=1)
    for im, lines, hidden in pages:
        if hidden:
            t = c.beginText(60, 780)
            t.setTextRenderMode(3)
            t.setFont("Helvetica", 9)
            t.textLines(hidden)
            c.drawText(t)
        if im is not None:
            c.drawImage(ImageReader(io.BytesIO(encode(im.convert("L"), "JPEG", quality=70))), 0, 0, 595, 842)
        for x, y, size, text in lines:
            c.setFont("Helvetica", size)
            c.drawString(x, 842 - y, text)
        c.showPage()
    c.save()
    return out.getvalue()


def body(rng, heading=None):
    """A native text page."""
    lines = [(60, 80, 18, heading)] if heading else []
    for i in range(24):
        lines.append((60, 130 + i * 22, 10, rng.choice(EN)[:100]))
    return None, lines, ""


def garble(text, how):
    if how == "shifted":  # a font without a usable character map
        return "".join(chr((ord(c) - 97 + 3) % 26 + 97) if c.islower() else c for c in text)
    return "".join(c if c in " \n" else chr(161 + ord(c) % 90) for c in text)


def pdfs(b, rng, sources):
    from PIL import Image

    blank = Image.new("L", (1240, 1754), 252)
    photos = [Image.open(p).convert("L") for p in sorted((DATA / "coco").glob("*.jpg"))[:12]]
    pages = {s: [x for x in sources if x[3] == s] for s in ("tune", "held")}
    for split, n in (("tune", 3), ("held", 6)):
        forms = [s for s in pages[split] if not s[0].startswith("page")]
        for i in range(n):
            def titled():
                p, facts = document(rng, french=i % 3 == 2)
                return p.im, facts["title"], facts

            def prose():
                p = Page((1240, 1754))
                y = 130
                while y < 1540:
                    y = p.wrap((130, y), " ".join(rng.sample(FR if i % 3 == 2 else EN, 3)), 24, 980) + 26
                return p.im, [], ""

            add = lambda kind, pp, **kw: b.add("pdf", f"{split}-{kind}-{i}.pdf", pdf(pp), split, "generated", kind=kind, pages=len(pp), **kw)
            name, im, words, _, facts = forms[i * 3 % len(forms)]
            b.add("pdf", f"{split}-scan-real-{i}.pdf", pdf([(im, [], "")]), split, "derived", words=None, source=name, kind="scan-real", pages=1, headings=facts["headings"], text=" ".join(w["text"] for w in words))
            im, title, facts = titled()
            add("scan", [(im, [], "")] + [prose() for _ in range(7)], headings=[title], title_page=1, date=facts["date"], reference=facts["reference"])
            im, title, _ = titled()
            late = (3, 5, 8, 4, 7, 10)[i]
            add("late-title", [(blank if j % 2 else photos[(i + j) % 12].resize((1240, 1754)), [], "") for j in range(late - 1)] + [(im, [], "")] + [prose() for _ in range(12 - late)], headings=[title], title_page=late)
            im, title, _ = titled()
            add("mixed-cover", [(im, [], "")] + [body(rng) for _ in range(5)], headings=[title], title_page=1)
            im, title, _ = titled()
            add("mixed-attachment", [body(rng, "Covering note")] + [(im, [], "")] + [prose() for _ in range(3)], headings=[title], title_page=2)
            im, title, _ = titled()
            for how in ("shifted", "symbols"):
                add("bad-layer-" + how, [(im, [], garble("\n".join(EN), how))] + [(prose()[0], [], garble("\n".join(EN), how))], headings=[title], title_page=1)
            im, title, _ = titled()
            add("photos", [(photos[(i + j) % 12].resize((1240, 1754)), [], "") for j in range(2)] + [(im, [], "")] + [(photos[(i + 5 + j) % 12].resize((1240, 1754)), [], "") for j in range(5)], headings=[title], title_page=3)
            title = rng.choice(TITLES_EN)
            add("native", [body(rng, title)] + [body(rng) for _ in range(4)], headings=[title], title_page=1)
            add("blank", [(blank, [], "")] * 4, headings=[])

    # Real documents printed to pictures, so the title and text are known.
    private = REPO / ".m3"
    if private.exists():
        import pypdfium2

        found = 0
        for path in sorted(p for p in private.glob("[0-9a-f]" * 64) if p.is_file()):
            data = path.read_bytes()
            if data[:5] != b"%PDF-":
                continue
            b.add("pdf-m3a", path.name[:12] + ".pdf", data, "coverage", "unlabelled", kind="m3a")
            d = pypdfium2.PdfDocument(data)
            split, scans, words = "tune" if found % 3 == 0 else "held", [], []
            for i in range(min(len(d), 8)):
                scans.append((d[i].render(scale=150 / 72, grayscale=True).to_pil(), [], ""))
                words.append(d[i].get_textpage().get_text_bounded())
            b.add("pdf", f"{split}-printed-{path.name[:12]}.pdf", pdf(scans), split, "rendered", source="m3a-" + path.name[:12], kind="printed", pages=len(scans), text="\n".join(words[:1]),
                  headings=[d.get_metadata_dict().get("Title", "")])
            found += 1

    good = pdf([(blank, [], "")] * 3)
    b.add("pdf-hostile", "cut.pdf", good[: len(good) // 2], "held", "generated", kind="hostile")
    b.add("pdf-hostile", "header.pdf", b"%PDF-1.7\n", "held", "generated", kind="hostile")
    b.add("pdf-hostile", "huge-page.pdf", good.replace(b"/MediaBox [ 0 0 595 842 ]", b"/MediaBox [ 0 0 99999 9 ]"), "held", "generated", kind="hostile")
    b.add("pdf-hostile", "many-pages.pdf", pdf([(photos[0].resize((300, 420)), [], "")] * 400), "held", "generated", kind="hostile")


if __name__ == "__main__":
    {"lock": lock, "fetch": fetch, "build": build}[sys.argv[1]]()
