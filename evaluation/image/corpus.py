"""Build the private image workspace for M4a.

    python3 evaluation/image/corpus.py fetch   # downloads 61 MB, once
    python3 evaluation/image/corpus.py build   # offline

Everything is written below .m3-images/, which Git and Docker ignore. Originals
are never modified. The manifest records how each file came to exist:

    independent  collected by NapierOne from separate web sources
    derived      re-encoded, resized or damaged from an independent file
    generated    drawn here, so its category is known by construction
"""

import hashlib
import io
import json
import os
import random
import struct
import sys
import urllib.request
import zipfile
import zlib
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
ROOT = REPO / ".m3-images"
LOCK = json.loads((HERE / "public.json").read_text())
os.umask(0o077)


def fetch():
    ROOT.mkdir(exist_ok=True)
    for src in LOCK:
        path = ROOT / src["name"]
        if path.exists() and hashlib.sha256(path.read_bytes()).hexdigest() == src["sha256"]:
            continue
        with urllib.request.urlopen(src["url"], timeout=120) as f:
            data = f.read(src["size"] + 1)
        if len(data) != src["size"] or hashlib.sha256(data).hexdigest() != src["sha256"]:
            raise SystemExit("download does not match the lock: " + src["name"])
        path.write_bytes(data)


def independent():
    """The 40 WebP pictures of M3a, then 300 web pictures."""
    m3a = []
    for path in sorted((REPO / ".m3").glob("[0-9a-f]" * 64)) if (REPO / ".m3").exists() else []:
        if path.is_file():
            head = path.open("rb").read(12)
            if head[8:] == b"WEBP":
                m3a.append(("m3a-" + path.name[:12] + ".webp", path.read_bytes()))
    yield from m3a
    for src in LOCK:
        with zipfile.ZipFile(ROOT / src["name"]) as z:
            for info in sorted(z.infolist(), key=lambda i: i.filename):
                suffix = Path(info.filename).suffix.lower()
                if suffix in (".jpg", ".png", ".gif") and info.file_size < 8 << 20:
                    yield Path(info.filename).name, z.read(info)


WORDS = (
    "harbour survey committee minutes annual budget review orchard pump station inspection schedule "
    "the of and for with from under between approved pending total north east delivery invoice contract"
).split()


class Builder:
    def __init__(self, out):
        from PIL import ImageFont

        self.out, self.rows, self.font = out, [], lambda size: ImageFont.load_default(size)

    def add(self, name, data, origin, kind, **extra):
        path = self.out / kind / name
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)
        self.rows.append(dict(path=str(path.relative_to(ROOT)), origin=origin, kind=kind, bytes=len(data), **extra))

    def save(self, im, fmt, **options):
        b = io.BytesIO()
        im.save(b, fmt, **options)
        return b.getvalue()


def screen(rng, font, size):
    from PIL import Image, ImageDraw

    w, h = size
    dark = rng.random() < 0.5
    ground, panel, ink = ((24, 26, 30), (38, 41, 48), (220, 222, 226)) if dark else ((250, 250, 252), (232, 235, 240), (30, 32, 36))
    accent = tuple(rng.randrange(40, 220) for _ in range(3))
    im = Image.new("RGB", size, ground)
    d = ImageDraw.Draw(im)
    unit = max(14, min(w, h) // 60)
    d.rectangle((0, 0, w, 3 * unit), fill=panel)
    side = 0 if h > w else w // 6
    d.rectangle((0, 3 * unit, side, h), fill=panel)
    y = 4 * unit
    while y < h - 3 * unit:
        if side:
            d.text((unit, y), " ".join(rng.sample(WORDS, 2)), fill=ink, font=font(unit))
        if rng.random() < 0.15:
            d.rounded_rectangle((side + unit, y, side + 9 * unit, y + 2 * unit), radius=6, fill=accent)
            y += unit
        elif rng.random() < 0.8:
            line = " ".join(rng.choices(WORDS, k=rng.randrange(3, 14 if w > h else 7)))
            d.text((side + unit, y), line, fill=ink, font=font(unit))
        y += int(1.7 * unit)
    return im


def page(rng, font, size, noisy):
    from PIL import Image, ImageChops, ImageDraw, ImageFilter

    w, h = size
    im = Image.new("L", size, 255)
    d = ImageDraw.Draw(im)
    unit = w // 62
    d.text((w // 8, h // 12), " ".join(rng.sample(WORDS, 3)).title(), fill=0, font=font(2 * unit))
    y = h // 7
    while y < h * 9 // 10:
        if rng.random() > 0.12:
            d.text((w // 8, y), " ".join(rng.choices(WORDS, k=rng.randrange(6, 10))), fill=10, font=font(unit))
        y += int(1.6 * unit)
    if not noisy:
        return im.convert("RGB")
    im = im.rotate(rng.uniform(-1.5, 1.5), fillcolor=250, resample=Image.BICUBIC).filter(ImageFilter.GaussianBlur(0.7))
    noise = Image.frombytes("L", (w // 2, h // 2), rng.randbytes((w // 2) * (h // 2))).resize(size, Image.BILINEAR)
    im = ImageChops.subtract(im, noise.point(lambda v: v // 14))
    return im


def enlarge(im, size, rng):
    """Upscaled pictures lack real fine detail, so film grain is added."""
    from PIL import Image, ImageChops, ImageOps

    big = ImageOps.fit(im.convert("RGB"), size, Image.BICUBIC)
    w, h = size
    tile = Image.frombytes("L", (1024, 1024), rng.randbytes(1 << 20)).point(lambda v: v // 20)
    grain = Image.new("L", size)
    for x in range(0, w, 1024):
        for y in range(0, h, 1024):
            grain.paste(tile, (x, y))
    return ImageChops.add(big, Image.merge("RGB", (grain,) * 3))


def png_bomb(w, h):
    def chunk(kind, body):
        return struct.pack(">I", len(body)) + kind + body + struct.pack(">I", zlib.crc32(kind + body))

    return (
        b"\x89PNG\r\n\x1a\n" + chunk(b"IHDR", struct.pack(">IIBBBBB", w, h, 8, 2, 0, 0, 0))
        + chunk(b"IDAT", zlib.compress(bytes(32 << 20), 9)) + chunk(b"IEND", b"")
    )


def build():
    from PIL import Image, ImageEnhance, ImageOps

    rng = random.Random(4004)
    out = ROOT / "files"
    b = Builder(out)
    originals = list(independent())
    photos = []
    for name, data in originals:
        im = None
        try:
            im = Image.open(io.BytesIO(data))
            im.load()
        except OSError:
            im = None
        b.add(name, data, "independent", "web", intact=im is not None)
        if im is not None and im.width * im.height >= 300_000 and im.format in ("WEBP", "JPEG"):
            photos.append((name, im.convert("RGB")))

    sizes = [(1920, 1080), (1366, 768), (2560, 1440), (1080, 2400), (1170, 2532)]
    for i in range(20):
        b.add(f"screen-{i:02}.png", b.save(screen(rng, b.font, sizes[i % 5]), "PNG"), "generated", "screenshot", label="screenshot")
    for i in range(20):
        size = (1240, 1754) if i % 4 else (2480, 3508)
        im = page(rng, b.font, size, True)
        if i % 5 == 4:
            b.add(f"scan-{i:02}.tiff", b.save(im, "TIFF", compression="tiff_lzw"), "generated", "scan", label="scanned-document")
        else:
            b.add(f"scan-{i:02}.jpg", b.save(im, "JPEG", quality=80), "generated", "scan", label="scanned-document")
    for i in range(10):
        b.add(f"page-{i:02}.png", b.save(page(rng, b.font, (1240, 1754), False), "PNG"), "generated", "page", label="document-page")

    big = [im for _, im in photos if im.width > im.height]
    for i in range(12):
        im = enlarge(big[i], (4000, 3000), rng)
        b.add(f"12mp-{i:02}.jpg", b.save(im, "JPEG", quality=88, progressive=i >= 9), "derived", "highres", megapixels=12)
    for i in range(4):
        im = enlarge(big[20 + i], (6000, 4000), rng)
        if i == 3:
            b.add(f"24mp-{i}.png", b.save(im, "PNG", compress_level=3), "derived", "large", megapixels=24)
        else:
            b.add(f"24mp-{i}.jpg", b.save(im, "JPEG", quality=85, progressive=i == 2), "derived", "large", megapixels=24)
    b.add("48mp.jpg", b.save(enlarge(big[25], (8000, 6000), rng), "JPEG", quality=80), "derived", "large", megapixels=48)

    for i in range(20):
        side = [16, 24, 32, 48, 64][i % 5]
        im = Image.new("RGBA", (side, side))
        im.paste(tuple(rng.randrange(256) for _ in range(3)) + (255,), (side // 8, side // 8, side * 7 // 8, side * 7 // 8))
        fmt = ["PNG", "GIF", "ICO", "PNG"][i % 4]
        b.add(f"icon-{i:02}.{fmt.lower()}", b.save(im, fmt), "generated", "icon", label="icon")
    for i in range(12):
        im = photos[30 + i][1].resize((900, 600)).convert("RGBA")
        im.putalpha(Image.linear_gradient("L").resize((900, 600)))
        data = b.save(im, "WEBP", lossless=i % 4 == 0, quality=80) if i % 2 else b.save(im, "PNG")
        b.add(f"alpha-{i:02}.{'webp' if i % 2 else 'png'}", data, "derived", "transparent")

    for i, (name, im) in enumerate(photos[:40]):
        w, h = im.size
        variants = dict(
            original=(im, "JPEG", dict(quality=92)),
            half=(im.resize((w // 2, h // 2), Image.LANCZOS), "JPEG", dict(quality=85)),
            low_quality=(im, "JPEG", dict(quality=25)),
            webp=(im, "WEBP", dict(quality=60)),
            png=(im, "PNG", {}),
            brighter=(ImageEnhance.Brightness(im).enhance(1.15), "JPEG", dict(quality=85)),
            gray=(ImageOps.grayscale(im), "JPEG", dict(quality=85)),
            crop5=(im.crop((w // 20, h // 20, w - w // 20, h - h // 20)), "JPEG", dict(quality=85)),
            mirrored=(ImageOps.mirror(im), "JPEG", dict(quality=85)),
            rotated=(im.rotate(90, expand=True), "JPEG", dict(quality=85)),
        )
        for v, (m, fmt, options) in variants.items():
            b.add(f"{i:02}-{v}.{fmt.lower()}", b.save(m, fmt, **options), "derived", "variant", family=i, variant=v)

    sources = {}
    for i, (name, im) in enumerate(photos[40:46]):
        im = im.resize((800, 600))
        for fmt, options in dict(JPEG=dict(quality=85), PNG={}, WEBP=dict(quality=75), GIF={}, TIFF=dict(compression="tiff_lzw"), BMP={}).items():
            sources[f"{i}.{fmt.lower()}"] = b.save(im, fmt, **options)
        sources[f"{i}-progressive.jpeg"] = b.save(im, "JPEG", quality=85, progressive=True)
        sources[f"{i}-lossless.webp"] = b.save(im, "WEBP", lossless=True)
    for name, data in sources.items():
        stem, ext = name.rsplit(".", 1)
        damage = {
            "cut10": data[: len(data) // 10], "cut50": data[: len(data) // 2], "cut90": data[: len(data) * 9 // 10],
            "zeroed": data[: len(data) // 2] + bytes(512) + data[len(data) // 2 + 512 :],
            "flipped": bytes(c ^ 0x5A if i % 4099 == 2000 else c for i, c in enumerate(data)),
        }
        for how, broken in damage.items():
            b.add(f"{stem}-{how}.{ext}", broken, "derived", "damaged", format=ext, damage=how)
    b.add("empty.png", b"", "generated", "hostile", expect="unknown")
    b.add("text.jpg", b"This is a text file with the wrong suffix.\n" * 20, "generated", "hostile", expect="unknown")
    b.add("header.jpg", sources["0.jpeg"][:4], "generated", "hostile", expect="damaged")
    b.add("bomb.png", png_bomb(60000, 60000), "generated", "hostile", expect="limited")
    b.add("line-bomb.png", png_bomb(2**31 - 1, 1), "generated", "hostile", expect="limited")
    b.add("short-data.png", png_bomb(4000, 3000), "generated", "hostile", expect="partial")
    gif = bytearray(sources["0.gif"])
    gif[6:10] = b"\xff\xff\xff\xff"
    b.add("bomb.gif", bytes(gif), "generated", "hostile", expect="limited")
    b.add("swapped.png", sources["1.jpeg"], "derived", "hostile", expect="decoded")
    b.add("noext", sources["1.webp"], "derived", "hostile", expect="decoded")
    b.add("random.webp", b"RIFF\xff\xff\xff\x7fWEBPVP8 " + rng.randbytes(20000), "generated", "hostile", expect="damaged")
    try:
        b.add("scene.avif", b.save(photos[0][1], "AVIF", quality=60), "derived", "hostile", expect="unsupported")
    except (KeyError, OSError, ValueError):
        pass
    for row in b.rows:
        row["sha256"] = hashlib.sha256((ROOT / row["path"]).read_bytes()).hexdigest()
    (ROOT / "manifest.json").write_text(json.dumps(b.rows, indent=1))
    kinds = {}
    for row in b.rows:
        kinds[row["kind"]] = kinds.get(row["kind"], 0) + 1
    print(json.dumps(kinds))


if __name__ == "__main__":
    {"fetch": fetch, "build": build}[sys.argv[1]]()
