"""Small controlled cases in which several kinds of evidence meet.

    .m3-ocr/venv/bin/python evaluation/fusion/fixtures.py

Base photos come from the tuning split of the M4b.2 corpus. Everything stays in
.m3-fusion/files/made, which is never committed. A case lists words that the
first name should hold ("want": each group needs one hit), words it must not
hold ("avoid"), and whether a confident name would be a mistake ("doubt").
"""

import io
import json
import random
from pathlib import Path

from PIL import Image, ImageDraw, ImageFont

ROOT = Path(__file__).resolve().parents[2]
OUT = ROOT / ".m3-fusion/files/made"
FONT = "/usr/share/fonts/truetype/dejavu/DejaVuSans{}.ttf"
MODELS = ["Zortrax M200", "Brother HL-2270DW", "Yamaha FG800", "Bosch SMV46", "Canon LBP6030", "Philips HD7459", "Casio PX-160", "Dell P2419H", "Sony CFD-S70", "Miele WDB020"]
SIGNS = ["OPEN DAILY", "NO PARKING", "FRESH COFFEE HERE", "ROAD CLOSED AHEAD", "SUMMER SALE", "TICKETS THIS WAY", "PUBLIC FOOTPATH", "WET FLOOR"]
TITLES = ["Harbour Dredging Survey", "Orchard Irrigation Plan", "Night Bus Timetable Review", "Museum Loan Agreement", "Reservoir Safety Inspection", "Playground Resurfacing Proposal", "Allotment Water Budget", "Bridge Repainting Schedule"]
APPS = [("Invoice Editor", "Customers"), ("Battery Settings", "Low power mode"), ("Trip Planner", "Add a stop"), ("Podcast Library", "Recently played"), ("Backup Status", "Last completed"), ("Print Queue", "Paused jobs"), ("Garden Diary", "New entry"), ("Voice Recorder", "Saved clips")]
BODY = "The group met in March to compare the measurements with those of earlier years and agreed which repairs should come first. Costs were checked against three quotations and will be reviewed again in the autumn."


def font(size, bold=False):
    return ImageFont.truetype(FONT.format("-Bold" if bold else ""), size)


def label(im, text, at, size, ink="black", paper="white"):
    im = im.convert("RGB")
    d, f = ImageDraw.Draw(im), font(size, True)
    x0, y0, x1, y1 = d.textbbox((0, 0), text, font=f)
    w, h, pad = x1 - x0, y1 - y0, size // 2
    x, y = int(im.width * at[0] - w / 2), int(im.height * at[1] - h / 2)
    x = max(pad, min(x, im.width - w - pad))
    d.rectangle((x - pad, y - pad, x + w + pad, y + h + pad), fill=paper, outline=ink, width=2)
    d.text((x - x0, y - y0), text, ink, f)
    return im


def page(lines):
    """lines: (text, size, bold, x, gap before)."""
    im = Image.new("RGB", (1240, 1754), "white")
    d, y = ImageDraw.Draw(im), 60
    for text, size, bold, x, gap in lines:
        y += gap
        f, row = font(size, bold), ""
        for w in text.split() + [None]:
            if w is None or d.textlength(row + " " + w, font=f) > 1130 - x:
                d.text((x, y), row, "black", f)
                y, row = y + int(size * 1.45), ""
            row = (row + " " + (w or "")).strip()
    return im


def screen(title, item, n):
    im = Image.new("RGB", (1280, 800), "#f3f4f6")
    d = ImageDraw.Draw(im)
    d.rectangle((0, 0, 1280, 64), fill="#1f4e79")
    d.text((28, 14), title, "white", font(30, True))
    d.rectangle((0, 64, 250, 800), fill="#dde3ea")
    for k, t in enumerate(["Home", "Search", item, "Help"]):
        d.text((28, 96 + 52 * k), t, "#222222", font(22))
    for k in range(5):
        d.rectangle((290, 100 + 120 * k, 1230, 200 + 120 * k), fill="white", outline="#c4c9cf")
        d.text((320, 130 + 120 * k), f"{item} {n + k}", "#333333", font(24))
    return im


def photos(kinds, taken):
    """Tuning photos that recognition is sure about, one per label."""
    names = [json.loads(l) for l in open(ROOT / ".m3-fusion/runs/dev/vis.names.jsonl")]
    out = {}
    for j in sorted(names, key=lambda j: j["path"]):
        n = (j["methods"]["fusion"] or [None])[0]
        if n and n["parts"][0]["is"] == kinds[0] and n["parts"][0]["text"] in kinds[1] and all(p["channel"] == "seen" for p in n["parts"]):
            path = ROOT / j["path"]
            if path not in taken and Image.open(path).width >= 400:
                out.setdefault(n["parts"][0]["text"], path)
    taken.update(out.values())
    return sorted(out.items())


THINGS = ["printer", "washing machine", "guitar", "acoustic guitar", "coffee maker", "microwave", "television", "computer", "laptop", "piano", "oven", "refrigerator", "camera", "telephone", "loudspeaker", "bottle", "drill", "clock", "violin", "toaster", "tractor", "calculator", "radio", "drum", "sewing machine"]
PLACES = ["road", "street", "car park", "coast", "beach", "bridge", "park", "garden", "railway station", "market", "mountain landscape", "lake", "forest", "forest path", "harbour", "church", "castle", "river", "field", "alley", "staircase", "snowy landscape", "desert", "waterfall", "swimming pool", "sports field"]


def main():
    OUT.mkdir(parents=True, exist_ok=True)
    rng, cases, taken = random.Random(43001), [], set()

    def put(kind, im, want, avoid=(), doubt=False, cut=0, **save):
        name = f"{len(cases):03d}.jpg"
        b = io.BytesIO()
        im.convert("RGB").save(b, "JPEG", quality=92, **save)
        raw = b.getvalue()
        (OUT / name).write_bytes(raw[: int(len(raw) * cut)] if cut else raw)
        cases.append(dict(file=name, kind=kind, want=want, avoid=list(avoid), doubt=doubt))

    things = photos(("thing", THINGS), taken)[:10]
    for (thing, path), model in zip(things, MODELS):
        im = Image.open(path)
        put("object with its model printed on it", label(im, model, (0.5, 0.85), max(22, im.width // 22)), [[thing.split()[-1]], [model.split()[0], model.split()[1]]])
    for (place, path), text in zip(photos(("place", PLACES), taken)[:8], SIGNS):
        im = Image.open(path)
        put("scene with a sign in the background", label(im, text, (rng.uniform(0.2, 0.8), 0.3), max(16, im.width // 32), "white", "#7a1f1f"), [[place.split()[0]]], text.split())
    for n, title in enumerate(TITLES):
        shout = ["PLEASE RETURN BY FRIDAY", "FOR INTERNAL USE ONLY", "NORTHFIELD DISTRICT COUNCIL", "DO NOT REMOVE FROM FILE"][n % 4]
        im = page([(shout, 34, True, 60, 0), (title, 40, True, 60, 90), (BODY, 24, False, 60, 50), (BODY, 24, False, 60, 40), ("Distribution: members and trustees", 24, False, 60, 60)])
        put("page with a prominent line that is not its title", im, [[w] for w in title.split()], shout.split())
    for n, (title, item) in enumerate(APPS):
        put("application window", screen(title, item, 40 + n), [[w] for w in title.split()])
    stored = ["Snowy mountain landscape", "Kitchen refrigerator", "Horse in a field", "Harbour at sunset", "Printer with paper", "Birthday cake", "Castle courtyard", "Bicycle workshop"]
    more = photos(("thing", ["dog", "cat", "bird", "flower", "boat", "ship", "train", "aircraft", "elephant", "zebra", "umbrella", "pizza", "butterfly", "insect", "fish", "car", "bus", "motorcycle"]), taken)[:8]
    for (thing, path), text in zip(more, stored):
        im = Image.open(path).convert("RGB")
        exif = Image.Exif()
        exif[0x010E] = text
        put("stored title that the picture contradicts", im, [], doubt=True, exif=exif)
    for (thing, path) in more[:6]:
        exif = Image.Exif()
        exif[0x010E] = f"Grandpa's {thing}"
        put("stored title that the picture supports", Image.open(path), [["grandpa"], [thing.split()[-1]]], exif=exif)
    for (thing, path), model in list(zip(things, MODELS))[:4]:
        im = Image.open(path)
        put("damaged photo", label(im, model, (0.5, 0.2), max(22, im.width // 22)), [], doubt=True, cut=0.6)
    for title in TITLES[:4]:
        put("damaged page", page([(title, 44, True, 60, 0), (BODY, 24, False, 60, 50), (BODY, 24, False, 60, 40)]), [], doubt=True, cut=0.6)
    (OUT / "cases.json").write_text(json.dumps(cases, indent=1))
    print(len(cases), "cases")


if __name__ == "__main__":
    main()
