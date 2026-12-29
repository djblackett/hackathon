"""Makes changed copies of pictures that people have described, for measure.py.

    .m3-vision/venv/bin/python -P evaluation/combine/photos.py dev|held

The pictures and their descriptions are those of evaluation/look. A picture and
everything made from it is one family. Three families in ten also get a file
name of another picture, which the program under test must not use.
"""

import io
import json
import random
import shutil
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont, PngImagePlugin

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-combine"


def encoded(im, fmt, **o):
    b = io.BytesIO()
    im.save(b, fmt, **o)
    return b.getvalue()


def make(job):
    half, i, case, others = job
    r = random.Random(f"{half}-{case['id']}")
    folder = WORK / f"pictures-{half}"
    source = Path(case["source"])
    source = source if source.is_absolute() else ROOT / source
    data = source.read_bytes()
    out = []

    def add(role, ext, b, base=folder):
        name = f"img_{r.randrange(10**6):06d}" if r.random() < .7 else f"{(others[r.randrange(len(others))]['word'] or 'summer holiday').replace(' ', '-')}-picture"
        sub = base / f"{i:03x}{len(out):x}"
        sub.mkdir(parents=True, exist_ok=True)
        p = sub / (name + ext)
        p.write_bytes(b)
        out.append(dict(path=str(p.relative_to(base)), family=i, case=case["stratum"], role=role, id=case["id"], apart=base != folder))

    add("whole", source.suffix, data)
    add("copy", "", data)
    add("copy elsewhere", source.suffix, data, WORK / f"pictures-{half}-elsewhere")
    try:
        im = Image.open(io.BytesIO(data)).convert("RGB")
        im.load()
    except Exception:  # some of these pictures are damaged on purpose
        return out
    w, h = im.size
    info = PngImagePlugin.PngInfo()
    info.add_text("Title", "Holiday in Lisbon")
    add("same pixels, lossless", ".png", encoded(im, "PNG", compress_level=1))
    add("same pixels, other details", ".png", encoded(im, "PNG", compress_level=6, pnginfo=info))
    add("saved again", ".jpg", encoded(im, "JPEG", quality=55))
    add("smaller", ".jpg", encoded(im.resize((max(1, w * 6 // 10), max(1, h * 6 // 10)), Image.LANCZOS), "JPEG", quality=80))
    small = im.copy()
    small.thumbnail((150, 150))
    add("thumbnail", ".jpg", encoded(small, "JPEG", quality=75))
    if min(w, h) >= 200:
        add("crop of the middle", ".jpg", encoded(im.crop((w // 6, h // 6, w * 5 // 6, h * 5 // 6)), "JPEG", quality=85))
        x, y = r.choice([0, w * 55 // 100]), r.choice([0, h * 55 // 100])
        add("crop of a corner", ".jpg", encoded(im.crop((x, y, x + w * 45 // 100, y + h * 45 // 100)), "JPEG", quality=85))
        drawn = im.copy()
        d = ImageDraw.Draw(drawn)
        size = max(14, h // 12)
        d.rectangle((0, h - 2 * size, w, h), fill="white")
        d.text((size, h - 2 * size + size // 3), r.choice(["Harbour festival", "Snow leopard rescue", "Invoice 20417", "Free kittens"]), fill="black", font=ImageFont.load_default(size))
        add("other words on it", ".jpg", encoded(drawn, "JPEG", quality=90))
    whole = encoded(im, "JPEG", quality=85)
    add("cut", ".jpg", whole[:int(len(whole) * r.uniform(.4, .8))])
    return out


def build(half):
    for name in (f"pictures-{half}", f"pictures-{half}-elsewhere"):
        if (WORK / name).exists():
            shutil.rmtree(WORK / name)  # made here
    cases = json.loads((ROOT / f".m3-vlm/cases/{half}.json").read_text())
    files = []
    with ThreadPoolExecutor(12) as pool:
        for x in pool.map(make, [(half, i, c, cases) for i, c in enumerate(cases)]):
            files += x
    (WORK / f"pictures-{half}.json").write_text(json.dumps(files))
    return files


if __name__ == "__main__":
    WORK.mkdir(exist_ok=True)
    print(len(build(sys.argv[1])), "files")
