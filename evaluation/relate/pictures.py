"""Pictures with known relations, for `relate --pictures`.

    python3 -P evaluation/relate/pictures.py fetch        # 3.6 GB of public data, once
    python3 -P evaluation/relate/pictures.py build dev|held

Everything is written below .m3-pictures/, which Git and Docker ignore. The two
halves share no source picture and no series: what comes from one picture, one
object, one scene, one film or one form is in one half only. Pictures that M4a
used are for development. Websites store one picture under several names, so a
picture from the web that resembles one of the development half is left out of
the other half. That is decided by a plain comparison of 16x16 cells and not by
the rules under test.

A copy was made here from a known source, or by the authors of Copydays by
hand, with prints, scans and paint. Separate photographs of one subject come
from Holidays, UKBench and raw films of the Xiph collection, some of them
taken by a camera that did not move.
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
import tarfile
import urllib.request
import zipfile
from concurrent.futures import ProcessPoolExecutor, ThreadPoolExecutor
from pathlib import Path

REPO = Path(__file__).resolve().parents[2]
ROOT = REPO / ".m3-pictures"
RAW = ROOT / "raw"
NAPIER = "https://s3.eu-north-1.amazonaws.com/napierone.com/NapierOne/Data/"
FILES = {
    "JPG-from-web-total.zip": NAPIER + "JPG/JPG-from-web-total.zip",
    "PNG-FROM-WEB-small.zip": NAPIER + "PNG/PNG-FROM-WEB-small.zip",
    "copydays_original.tar.gz": "https://dl.fbaipublicfiles.com/vissl/datasets/copydays_original.tar.gz",
    "copydays_strong.tar.gz": "https://dl.fbaipublicfiles.com/vissl/datasets/copydays_strong.tar.gz",
    "ukbench.zip": "https://archive.org/download/ukbench/ukbench.zip",
    "jpg1.tar.gz": "ftp://ftp.inrialpes.fr/pub/lear/douze/data/jpg1.tar.gz",
}
# Films as raw frames. In the first group the camera stands still.
FILMS = """akiyo_cif hall_monitor_cif container_cif bridge_close_cif bridge_far_cif news_cif silent_cif mother_daughter_cif deadline_cif
paris_cif pamphlet_cif sign_irene_cif bowing_cif mad900_cif FourPeople_1280x720_60 Johnny_1280x720_60 KristenAndSara_1280x720_60 ducks_take_off_420_720p50
crowd_run_1080p50 park_joy_420_720p50 old_town_cross_420_720p50 in_to_tree_420_720p50 pedestrian_area_1080p25 riverbed_1080p25 rush_hour_1080p25 blue_sky_1080p25
720p50_mobcal_ter 720p50_shields_ter 720p50_parkrun_ter 720p5994_stockholm_ter life_1080p30 factory_1080p30 dinner_1080p30
city_4cif crew_4cif harbour_4cif ice_4cif foreman_cif coastguard_cif flower_cif husky_cif highway_cif mobile_cif""".split()
FRAMES = [0, 2, 12, 60]
os.umask(0o077)


def half(source, seen=False):
    if seen:
        return "dev"
    return "dev" if hashlib.sha256(("m6c3|" + source).encode()).digest()[0] < 90 else "held"


def seed(*what):
    return random.Random("|".join(map(str, what)))


def film(name):
    """Four frames, read by their place in the file, as lossless pictures."""
    from PIL import Image

    out = RAW / "films"
    if (out / f"{name}-{len(FRAMES) - 1}.png").exists():
        return name, None
    url = f"https://media.xiph.org/video/derf/y4m/{name}.y4m"

    def part(at, n):
        q = urllib.request.Request(url, headers={"Range": f"bytes={at}-{at + n - 1}"})
        with urllib.request.urlopen(q, timeout=60) as f:
            if f.status != 206:
                raise OSError("no ranges")
            return f.read()

    try:
        head = part(0, 256).split(b"\n")[0]
        w, h = int(re.search(rb" W(\d+)", head)[1]), int(re.search(rb" H(\d+)", head)[1])
        kind = re.search(rb" C(\w+)", head)
        if kind and not kind[1].startswith(b"420") or b"p10" in head:
            return name, "not 4:2:0"
        size = w * h * 3 // 2
        for k, n in enumerate(FRAMES):
            b = part(len(head) + 1 + n * (size + 6), size + 6)
            if not b.startswith(b"FRAME\n") or len(b) != size + 6:
                return name, "short"
            b = b[6:]
            y = Image.frombytes("L", (w, h), b[: w * h]).point(lambda v: min(255, max(0, round((v - 16) * 255 / 219))))
            cs = [Image.frombytes("L", (w // 2, h // 2), b[w * h + i * (w * h // 4) :][: w * h // 4]).point(lambda v: min(255, max(0, round(128 + (v - 128) * 255 / 224)))).resize((w, h), Image.BILINEAR) for i in (0, 1)]
            Image.merge("YCbCr", (y, *cs)).convert("RGB").save(out / f"{name}-{k}.png", compress_level=3)
        return name, None
    except (OSError, TypeError) as e:
        return name, str(e)


def fetch():
    RAW.mkdir(parents=True, exist_ok=True)
    (RAW / "films").mkdir(exist_ok=True)
    lock = json.loads((Path(__file__).parent / "pictures.json").read_text()) if (Path(__file__).parent / "pictures.json").exists() else {}
    for name, url in FILES.items():
        path = RAW / name
        if not path.exists():
            subprocess.run(["curl", "-sSfL", "--retry", "3", "-o", str(path), url], check=True)
        with path.open("rb") as f:
            got = hashlib.file_digest(f, "sha256").hexdigest()
        if lock.setdefault(name, got) != got:
            raise SystemExit("the download does not match the lock: " + name)
    (Path(__file__).parent / "pictures.json").write_text(json.dumps(lock, indent=1) + "\n")
    with ThreadPoolExecutor(6) as ex:
        print([r for r in ex.map(film, FILMS) if r[1]])


# ---- copies


def encode(im, fmt, **o):
    b = io.BytesIO()
    im.save(b, fmt, **o)
    return b.getvalue()


def jpegtran(data, *options):
    p = subprocess.run(["jpegtran", "-copy", "none", *options], input=data, capture_output=True)
    return p.stdout if p.returncode == 0 and p.stdout else None


def jpg(im, q):
    return encode(im, "JPEG", quality=q), "jpg"


def scaled(im, f):
    from PIL import Image

    return im.resize((max(1, round(im.width * f)), max(1, round(im.height * f))), Image.LANCZOS)


def cropped(im, area, rng):
    """A window with this share of the area, of about the same shape."""
    a = rng.uniform(0.85, 1.18)
    w, h = min(im.width, round(im.width * area**0.5 * a)), min(im.height, round(im.height * area**0.5 / a))
    x, y = rng.randint(0, im.width - w), rng.randint(0, im.height - h)
    return im.crop((x, y, x + w, y + h)), [x / im.width, y / im.height, (x + w) / im.width, (y + h) / im.height]


def edit(im, how, rng):
    """Changes one place and returns it as shares of the size."""
    from PIL import ImageDraw, ImageFont

    im = im.copy()
    w, h = im.size
    d = ImageDraw.Draw(im)
    if how == "text":
        f = ImageFont.load_default(max(10, h // 12))
        x, y = rng.randint(0, w // 3), rng.randint(0, h * 3 // 4)
        d.text((x, y), "Best wishes 2024", fill=rng.choice([(255, 255, 255), (250, 220, 30), (0, 0, 0)]), font=f)
        box = d.textbbox((x, y), "Best wishes 2024", font=f)
    else:
        area = rng.uniform(0.04, 0.12)
        bw, bh = int(w * area**0.5), int(h * area**0.5)
        x, y = rng.randint(0, w - bw), rng.randint(0, h - bh)
        box = (x, y, x + bw, y + bh)
        if how == "cover":
            d.rectangle(box, fill=tuple(rng.randrange(256) for _ in range(3)))
        else:  # another place of the same picture is copied over this one
            u, v = (x + w // 2) % max(1, w - bw), (y + h // 2) % max(1, h - bh)
            im.paste(im.crop((u, v, u + bw, v + bh)), (x, y))
    return im, [max(0, box[0] / w), max(0, box[1] / h), min(1, box[2] / w), min(1, box[3] / h)]


def variant(how, data, im, rng):
    """One copy: bytes, suffix and what is known about it."""
    from PIL import Image, ImageEnhance, ImageOps

    kind, _, value = how.partition(":")
    isjpeg = data[:3] == b"\xff\xd8\xff"
    if kind == "note":  # the pixels stay as they are
        if isjpeg:
            note = b"\xff\xfe\x00\x12saved by a test."
            return data[:2] + note + data[2:], "jpg", {}
        return (encode(Image.open(io.BytesIO(data)), "PNG", compress_level=1), "png", {}) if data[:4] == b"\x89PNG" else None
    if kind == "lossless":
        if isjpeg:
            b = jpegtran(data, "-progressive")
            return b and (b, "jpg", {})
        if data[:4] == b"\x89PNG" and im.mode == "RGB":
            return encode(im, *(("BMP",) if rng.random() < 0.5 else ("TIFF",))), "bin", {}
        return None
    if im.mode in ("RGBA", "LA", "PA") or "transparency" in im.info:  # what is transparent becomes white
        over = im.convert("RGBA")
        im = Image.new("RGBA", im.size, "white")
        im.alpha_composite(over)
    im = im.convert("RGB")
    if kind == "jpeg":
        return *jpg(im, int(value)), {}
    if kind == "webp":
        return encode(im, "WEBP", quality=int(value)), "webp", {}
    if kind == "png":
        return encode(im, "PNG", compress_level=3), "png", {}
    if kind == "gif":
        return encode(im, "GIF"), "gif", {}
    if kind == "scale":
        return *jpg(scaled(im, int(value) / 100), 85), {}
    if kind == "thumb":
        return *jpg(scaled(im, int(value) / max(im.size)), 80), {}
    if kind == "tone":
        m = dict(gray=lambda: ImageOps.grayscale(im), brighter=lambda: ImageEnhance.Brightness(im).enhance(1.2), contrast=lambda: ImageEnhance.Contrast(im).enhance(1.25), darker=lambda: im.point(lambda v: round(255 * (v / 255) ** 1.3)), faded=lambda: ImageEnhance.Color(im).enhance(0.5))[value]()
        return *jpg(m, 85), {}
    if kind == "turn":
        op = dict(mirror=Image.Transpose.FLIP_LEFT_RIGHT, r90=Image.Transpose.ROTATE_90, r180=Image.Transpose.ROTATE_180, r270=Image.Transpose.ROTATE_270)[value]
        return *jpg(im.transpose(op), 85), {}
    if kind == "crop":
        m, box = cropped(im, int(value) / 100, rng)
        if rng.random() < 0.3:
            m = scaled(m, rng.uniform(0.5, 0.95))
        return *jpg(m, 85), dict(box=box)
    if kind == "border":
        return *jpg(ImageOps.expand(im, max(4, min(im.size) // 12), fill=(255, 255, 255)), 85), {}
    if kind == "edit":
        m, box = edit(im, value, rng)
        return *jpg(m, 85), dict(box=box)
    if kind == "cut":
        return data[: len(data) * int(value) // 100], "cut", {}
    if kind == "hole":  # one block of the disk is lost
        at = (len(data) * int(value) // 100) // 512 * 512
        return data[:at] + bytes(4096) + data[at + 4096 :], "hole", {}
    raise ValueError(how)


HOWS = """note lossless jpeg:90 jpeg:75 jpeg:50 jpeg:30 webp:80 webp:50 png gif scale:75 scale:50 scale:25 scale:200 thumb:160 tone:gray tone:brighter tone:contrast tone:darker tone:faded
turn:mirror turn:r90 turn:r180 turn:r270 crop:90 crop:75 crop:50 crop:30 border edit:text edit:cover edit:paste cut:75 cut:50 cut:30 hole:60""".split()


def make(job):
    """Writes one source with its copies."""
    from PIL import Image

    Image.MAX_IMAGE_PIXELS = 200_000_000
    out, source, series, kind, data, hows, extra = job
    rows = []

    def put(b, suffix, how, **known):
        name = hashlib.sha256(f"{source}|{how}".encode()).hexdigest()[:20] + "." + suffix
        (out / name).write_bytes(b)
        rows.append(dict(path=name, source=source, series=series, kind=kind, how=how, **known, **extra))

    if isinstance(data, Path):
        data = data.read_bytes()
    elif not isinstance(data, bytes):  # a member of an archive
        with zipfile.ZipFile(RAW / data[0]) as z:
            data = z.read(data[1])
    try:
        im = Image.open(io.BytesIO(data))
        im.load()
        size = im.size
    except (OSError, SyntaxError, ValueError):
        put(data, "bin", "source", unreadable=True)
        return rows
    put(data, "bin", "source", size=size)
    rng = seed(source)
    for how in hows:
        if min(size) < 120 and how.partition(":")[0] in ("crop", "edit", "border", "thumb"):
            continue
        try:
            v = variant(how, data, im, rng)
        except (OSError, ValueError):
            continue
        if v:
            put(v[0], v[1], how, size=size, **v[2])
    return rows


# ---- pictures that must not be called copies


def drawn(which):
    """Forms filled in twice, screens of one program, charts of one kind, and
    pages of two revisions of a document. Yields (source, series, kind, picture,
    copies)."""
    from PIL import Image, ImageDraw, ImageFont

    font = ImageFont.load_default
    words = "harbour survey committee minutes annual budget review orchard pump station inspection schedule delivery invoice contract north east approved pending total the of and for with from under between".split()

    for n in range(60):
        if half(f"form{n}") != which:
            continue
        r = seed("form", n)
        labels = [" ".join(r.sample(words, 2)).title() + ":" for _ in range(16)]
        title, ink = " ".join(r.sample(words, 3)).upper(), tuple(r.randrange(90) for _ in range(3))
        for k in range(6):
            im = Image.new("RGB", (1240, 1754), "white")
            d = ImageDraw.Draw(im)
            d.rectangle((60, 60, 1180, 170), outline=ink, width=4)
            d.text((90, 90), title, fill=ink, font=font(44))
            q = seed("form", n, k)
            for i, label in enumerate(labels):
                y = 240 + 90 * i
                d.text((90, y), label, fill=ink, font=font(26))
                d.line((480, y + 40, 1150, y + 40), fill=(120, 120, 120), width=2)
                d.text((490, y), " ".join(q.sample(words, 2)) + f" {q.randrange(10**5)}", fill=(20, 20, 90), font=font(26))
            yield f"form{n}-{k}", f"form{n}", "form", im, ["jpeg:75", "scale:50"] if k < 2 else []

    for n in range(40):
        if half(f"program{n}") != which:
            continue
        r = seed("program", n)
        size = r.choice([(1920, 1080), (1366, 768), (1440, 900)])
        dark = r.random() < 0.5
        ground, panel, ink = ((24, 26, 30), (38, 41, 48), (220, 222, 226)) if dark else ((250, 250, 252), (225, 229, 236), (30, 32, 36))
        accent = tuple(r.randrange(40, 220) for _ in range(3))
        menu = [" ".join(r.sample(words, 2)) for _ in range(14)]
        for k in range(6):
            im = Image.new("RGB", size, ground)
            d = ImageDraw.Draw(im)
            w, h = size
            d.rectangle((0, 0, w, 60), fill=panel)
            d.rectangle((0, 60, w // 6, h), fill=panel)
            for i, m in enumerate(menu):
                d.text((16, 90 + 44 * i), m, fill=ink, font=font(18))
            q = seed("program", n, k)
            d.rectangle((4, 84 + 44 * (k % 14), w // 6 - 4, 84 + 44 * (k % 14) + 36), outline=accent, width=2)
            y = 90
            while y < h - 40:
                d.text((w // 6 + 30, y), " ".join(q.choices(words, k=q.randrange(3, 14))), fill=ink, font=font(20))
                y += 34
            yield f"program{n}-{k}", f"program{n}", "screen", im, ["jpeg:75", "scale:50"] if k < 2 else []

    for n in range(40):
        if half(f"chart{n}") != which:
            continue
        r = seed("chart", n)
        colours = [tuple(r.randrange(30, 230) for _ in range(3)) for _ in range(6)]
        title = " ".join(r.sample(words, 3)).title()
        for k in range(5):
            q = seed("chart", n, k)
            im = Image.new("RGB", (900, 600), "white")
            d = ImageDraw.Draw(im)
            d.text((300, 20), title, fill="black", font=font(28))
            d.line((80, 520, 860, 520), fill="black", width=2)
            d.line((80, 80, 80, 520), fill="black", width=2)
            if n % 2:
                for i in range(6):
                    v = q.randrange(60, 420)
                    d.rectangle((120 + 120 * i, 520 - v, 200 + 120 * i, 520), fill=colours[i])
            else:
                for c in colours[:3]:
                    v, line = q.randrange(150, 450), []
                    for i in range(40):
                        v = min(510, max(90, v + q.randrange(-35, 36)))
                        line.append((80 + 20 * i, v))
                    d.line(line, fill=c, width=3)
            yield f"chart{n}-{k}", f"chart{n}", "chart", im, ["jpeg:75"] if k < 2 else []

    for n in range(80):
        if half(f"letter{n}") != which:
            continue
        r = seed("letter", n)
        body = [r.choices(words, k=11) for _ in range(38)]
        for k in range(3):
            if k:  # a revision changes a few words
                for _ in range(r.choice([1, 2, 6])):
                    body[r.randrange(len(body))][r.randrange(11)] = r.choice(["revised", "amended", "41250", "cancelled"])
            im = Image.new("RGB", (1240, 1754), "white")
            d = ImageDraw.Draw(im)
            for i, line in enumerate(body):
                d.text((110, 120 + 40 * i), " ".join(line), fill=(15, 15, 15), font=font(24))
            yield f"letter{n}-{k}", f"letter{n}", "letter", im, ["jpeg:60", "scale:60"]


def web():
    for name, stem, every in (("JPG-from-web-total.zip", "jpg", 3), ("PNG-FROM-WEB-small.zip", "png", 2)):
        with zipfile.ZipFile(RAW / name) as z:
            for f in sorted(i.filename for i in z.infolist() if not i.is_dir() and re.search(r"\.(jpe?g|png)$", i.filename, re.I)):
                n = Path(f).name[:4]
                yield name, f, stem + n, half(stem + n, seen=int(n) <= 100), every


def cells(job):
    """A picture as 16x16 cells of equal mean and contrast, or None."""
    from PIL import Image

    with zipfile.ZipFile(RAW / job[0]) as z:
        try:
            im = Image.open(io.BytesIO(z.read(job[1])))
            im.draft("L", (64, 64))
            v = list(im.convert("L").resize((16, 16), Image.BOX).getdata())
        except (OSError, SyntaxError, ValueError, Image.DecompressionBombError):
            return None
    mean = sum(v) / 256
    spread = (sum((x - mean) ** 2 for x in v) / 256) ** 0.5
    return [(x - mean) / max(spread, 1) for x in v]


def resembling():
    """Sources of the held-out half that resemble one for development."""
    import numpy

    kept = ROOT / "resembling.json"
    if not kept.exists():
        all_ = list(web())
        with ProcessPoolExecutor(14) as ex:
            found = list(ex.map(cells, all_, chunksize=32))
        m = {h: [(a[2], c) for a, c in zip(all_, found) if a[3] == h and c] for h in ("dev", "held")}
        # The product of two normalised pictures is their correlation.
        like = numpy.array([c for _, c in m["held"]]) @ numpy.array([c for _, c in m["dev"]]).T / 256
        kept.write_text(json.dumps(sorted(s for (s, _), x in zip(m["held"], like.max(1)) if x > 0.9)))
    return set(json.loads(kept.read_text()))


def archives(which):
    """Real pictures: (source, series, kind, data, copies, more)."""
    left = resembling() if which == "held" else set()
    print(len(left), "pictures left out of this half")
    for name, f, source, part, every in web():
        if part != which or source in left:
            continue
        r = seed("hows", source)
        yield source, source, "web", (name, f), r.sample(HOWS, 5) if r.randrange(every) == 0 else [], {}
    with zipfile.ZipFile(RAW / "ukbench.zip") as z:
        shots = sorted(i.filename for i in z.infolist() if re.search(r"full/ukbench\d+\.jpg$", i.filename))
    for f in shots:
        n = int(re.search(r"(\d+)\.jpg", f)[1])
        series = f"object{n // 4}"
        r = seed(series)
        if half(series) != which or r.random() > (0.35 if which == "dev" else 0.5):
            continue
        yield f"object{n}", series, "object", ("ukbench.zip", f), seed("hows", n).sample(HOWS, 1) if n % 4 == 0 else [], {}


def folder(name):
    out = RAW / name.split(".")[0]
    if not out.exists():
        part = out.with_suffix(".part")
        part.mkdir()
        with tarfile.open(RAW / name) as t:
            t.extractall(part, filter="data")
        part.rename(out)
    return sorted(p for p in out.rglob("*.jpg"))


def build(which):
    out = ROOT / which
    if out.exists():
        shutil.rmtree(out)
    out.mkdir(parents=True)
    jobs = [(out, *a) for a in archives(which)]
    original = {p.stem: p for p in folder("copydays_original.tar.gz")}
    strong = folder("copydays_strong.tar.gz")
    for p in original.values():
        if half(p.stem[:4]) == which:
            jobs.append((out, "days" + p.stem[:4], "days" + p.stem[:4], "hand", p, seed(p.stem).sample(HOWS, 2), {}))
    for p in folder("jpg1.tar.gz"):
        if half("holiday" + p.stem[:4]) == which:
            jobs.append((out, "holiday" + p.stem, "holiday" + p.stem[:4], "scene", p, seed("hows", p.stem).sample(HOWS, 1) if p.stem.endswith("00") else [], {}))
    for p in sorted((RAW / "films").glob("*.png")):
        name = p.stem.rpartition("-")[0]
        if half("film" + name) == which:
            jobs.append((out, "film" + p.stem, "film" + name, "film", p, seed("hows", p.stem).sample(HOWS, 3), {}))
    rows = []
    with ProcessPoolExecutor(14) as ex:
        for r in ex.map(make, jobs, chunksize=16):
            rows += r
        drawings = [(out, s, f, k, encode(im, "PNG", compress_level=3), hows, {}) for s, f, k, im, hows in drawn(which)]
        for r in ex.map(make, drawings, chunksize=8):
            rows += r
    for p in strong:
        if half(p.stem[:4]) == which:
            name = hashlib.sha256(p.name.encode()).hexdigest()[:20] + ".jpg"
            shutil.copyfile(p, out / name)
            rows.append(dict(path=name, source="days" + p.stem[:4], series="days" + p.stem[:4], kind="hand", how="strong"))
    (ROOT / f"{which}.json").write_text(json.dumps(rows))
    count = {}
    for r in rows:
        count[r["kind"]] = count.get(r["kind"], 0) + 1
    print(len(rows), count, len({r["source"] for r in rows}), "sources", len({r["series"] for r in rows}), "series")


if __name__ == "__main__":
    fetch() if sys.argv[1] == "fetch" else build(sys.argv[2])
