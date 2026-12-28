"""Build the private picture workspace for M4b.2.

    PY=.m3-vision/venv/bin/python           # pillow, numpy, pyarrow
    $PY -P evaluation/vision/corpus.py lock    # choose files again and rewrite public.json
    $PY -P evaluation/vision/corpus.py fetch   # about 1.1 GB, hash-checked
    $PY -P evaluation/vision/corpus.py build   # offline

Everything is written below .m3-vision/, which Git and Docker ignore. Nothing
from a public dataset is committed. Each source picture belongs to one split,
and every altered copy stays in the split of its source:

    tune  used to choose prompts, thresholds and rules
    held  used for the reported numbers only

The labels were made by the dataset authors for recognition research. They say
what is in a picture, and nothing about what a good filename would be.
"""

import csv
import hashlib
import io
import json
import os
import random
import sys
import tarfile
import urllib.request
import zipfile
from collections import defaultdict
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

HERE = Path(__file__).resolve().parent
REPO = HERE.parents[1]
ROOT = REPO / ".m3-vision"
DATA = ROOT / "data"
LOCK = HERE / "public.json"
SEED = 42002
os.umask(0o077)

HF = "https://huggingface.co/datasets/"
ARCHIVES = {
    "coco/annotations_trainval2017.zip": "http://images.cocodataset.org/annotations/annotations_trainval2017.zip",
    "oi/val-labels.csv": "https://storage.googleapis.com/openimages/v7/oidv7-val-annotations-human-imagelabels.csv",
    "oi/val-labels-old.csv": "https://storage.googleapis.com/openimages/v5/validation-annotations-human-imagelabels.csv",
    "oi/classes.csv": "https://storage.googleapis.com/openimages/v7/oidv7-class-descriptions.csv",
    "rvl-test.parquet": HF + "jordyvl/rvl_cdip_100_examples_per_class/resolve/main/data/test-00000-of-00001-d5e0db6590d27073.parquet",
    "ai2d-0.parquet": HF + "lmms-lab-encoder/ai2d/resolve/main/data/test-00000-of-00002.parquet",
    "chartqa-test.parquet": HF + "HuggingFaceM4/ChartQA/resolve/main/data/test-00000-of-00001-e2cd0b7a0f9eb20d.parquet",
    "rico-test-0.parquet": HF + "rootsautomation/RICO-Screen2Words/resolve/main/data/test-00000-of-00002.parquet",
    "imagenetv2-0.tar": HF + "clip-benchmark/wds_imagenetv2/resolve/main/test/0.tar",
    "imagenetv2-names.txt": HF + "clip-benchmark/wds_imagenetv2/resolve/main/classnames.txt",
}
# Single files are listed as id and SHA-256 only, to keep the lock readable.
SINGLES = {
    "coco": "http://images.cocodataset.org/val2017/{}.jpg",
    "oi": "https://open-images-dataset.s3.amazonaws.com/validation/{}.jpg",
    "places": HF + "rumenguin/places365-val/resolve/main/images/{}.jpg",
    "web": HF + "silatus/1k_Website_Screenshots_and_Metadata/resolve/main/{}/screenshot.png",
}
TERMS = {
    "COCO": "Annotations CC BY 4.0; pictures under their Flickr terms",
    "Open Images": "Annotations CC BY 4.0; pictures CC BY 2.0",
    "Places365": "Non-commercial research and education; the mirror's MIT label does not change that",
    "ImageNetV2": "MIT for the collection; pictures belong to their owners",
    "RVL-CDIP": "Tobacco litigation documents, research use",
    "AI2D": "CC BY-SA 4.0 for the annotations; pictures belong to their owners",
    "ChartQA": "GPL-3.0",
    "RICO-Screen2Words": "CC BY 4.0",
    "1k Website Screenshots": "CC BY-NC-SA 4.0",
}
RVL = "letter,form,email,handwritten,advertisement,scientific report,scientific publication,specification,file folder,news article,budget,invoice,presentation,questionnaire,resume,memo".split(",")
# Labels searched for on purpose, so that rarer subjects are represented.
WANTED = """Guitar|Acoustic guitar|Electric guitar|Piano|Drum|Microphone|Violin|Saxophone|Trumpet|Flute|Accordion|Laptop|Computer keyboard|Mobile phone|Camera|Television
Screenshot|Diagram|Map|Painting|Drawing|Cartoon|Sketch|Logo|Poster|Harbor|Beach|Mountain|Forest|Snow|Waterfall|Lake|Desert|City|Skyscraper|Street|Castle|Church|Stadium|Library
Wedding|Concert|Party|Crowd|Bread|Pizza|Cake|Wine|Salad|Sushi|Ice cream|Fruit|Vegetable|Dog|Cat|Horse|Bird|Fish|Insect|Butterfly|Flower|Tree|Cactus|Car|Truck|Bus|Train
Airplane|Boat|Ship|Bicycle|Motorcycle|Helicopter|Football|Tennis|Skiing|Swimming|Chair|Couch|Bed|Clock|Lamp|Book|Toy|Shoe|Watch|Jewellery|Kitchen|Bedroom|Classroom|Sunset|Fireworks""".replace("\n", "|").split("|")


def digest(b):
    return hashlib.sha256(b).hexdigest()


def get(url, limit=400 << 20):
    with urllib.request.urlopen(urllib.request.Request(url, headers={"User-Agent": "vision-evaluation"}), timeout=90) as f:
        data = f.read(limit + 1)
    if len(data) > limit:
        raise SystemExit("too large: " + url)
    return data


def coco():
    with zipfile.ZipFile(DATA / "coco/annotations_trainval2017.zip") as z:
        return json.loads(z.read("annotations/instances_val2017.json"))


def openimages():
    """Labels that people confirmed or rejected, per picture."""
    names = dict(csv.reader(open(DATA / "oi/classes.csv", encoding="utf-8")))
    out = defaultdict(lambda: ({}, {}))
    for f in ("val-labels-old.csv", "val-labels.csv"):
        for r in csv.DictReader(open(DATA / "oi" / f)):
            yes = float(r["Confidence"]) == 1
            out[r["ImageID"]][0 if yes else 1][names.get(r["LabelName"], r["LabelName"])] = 1
    return {i: (sorted(y), sorted(set(n) - set(y))) for i, (y, n) in out.items()}


def choose():
    rng = random.Random(SEED)
    ids = {"coco": [f"{i['id']:012}" for i in rng.sample(sorted(coco()["images"], key=lambda i: i["id"]), 600)]}
    labels, chosen = openimages(), set()
    by = defaultdict(list)
    for i in sorted(labels):
        for n in labels[i][0]:
            by[n].append(i)
    for n in WANTED:
        chosen.update(rng.sample(by[n], min(9, len(by[n]))))
    chosen.update(rng.sample(sorted(labels), 300))
    ids["oi"] = sorted(chosen)
    tree = json.loads(get(HF.replace("datasets/", "api/datasets/") + "rumenguin/places365-val/tree/main/images?limit=1000"))

    def two(d):
        files = json.loads(get(HF.replace("datasets/", "api/datasets/") + f"rumenguin/places365-val/tree/main/{urllib.request.quote(d)}?limit=1000"))
        names = sorted(f["path"] for f in files if f["path"].endswith(".jpg"))
        return [n.removeprefix("images/").removesuffix(".jpg") for n in random.Random(d).sample(names, 2)]

    with ThreadPoolExecutor(12) as pool:
        ids["places"] = sorted(n for pair in pool.map(two, sorted(t["path"] for t in tree if t["type"] == "directory")) for n in pair)
    ids["web"] = [f"{i:04}" for i in sorted(rng.sample(range(1, 1000), 60))]
    return ids


def lock():
    archives = {n: dict(url=u) for n, u in ARCHIVES.items()}
    fetch(dict(archives=archives, singles={}), check=False)
    singles = {k: {i: "" for i in v} for k, v in choose().items()}
    fetch(dict(archives={}, singles=singles), check=False)
    for n, r in archives.items():
        b = (DATA / n).read_bytes()
        r.update(sha256=digest(b), size=len(b))
    for k, v in singles.items():
        for i in list(v):
            path = single(k, i)
            if path.exists():
                v[i] = digest(path.read_bytes())
            else:
                del v[i]
    LOCK.write_text(json.dumps(dict(seed=SEED, terms=TERMS, urls=SINGLES, archives=archives, singles=singles), indent=0) + "\n")


def single(kind, i):
    return DATA / kind / (i.replace("/", "__") + (".png" if kind == "web" else ".jpg"))


def fetch(want=None, check=True):
    want = want or json.loads(LOCK.read_text())
    todo = [(DATA / n, r["url"], r.get("sha256")) for n, r in want["archives"].items()]
    todo += [(single(k, i), SINGLES[k].format(urllib.request.quote(i)), h) for k, v in want["singles"].items() for i, h in v.items()]

    def one(job):
        path, url, want = job
        if path.exists() and (not check or digest(path.read_bytes()) == want):
            return
        try:
            data = get(url)
        except OSError as e:
            if check:
                raise SystemExit(f"{url}: {e}")
            return  # lock() drops it
        if check and digest(data) != want:
            raise SystemExit("download does not match the lock: " + url)
        path.parent.mkdir(parents=True, exist_ok=True)
        path.write_bytes(data)

    with ThreadPoolExecutor(24) as pool:
        list(pool.map(one, todo))


# --- building ----------------------------------------------------------------

def parquet(name, count, rng, label=None, per=None):
    """Distinct pictures from one shard, optionally the same number per label."""
    import pyarrow.parquet as pq

    t = pq.read_table(DATA / name, columns=["image"] + ([label] if label else []))
    seen, out, used = set(), [], defaultdict(int)
    order = list(range(len(t)))
    rng.shuffle(order)
    for i in order:
        b = t["image"][i].as_py()["bytes"]
        k = t[label][i].as_py() if label else None
        if digest(b) in seen or per and used[k] == per:
            continue
        seen.add(digest(b))
        used[k] += 1
        out.append((i, b, k))
        if len(out) == count:
            break
    return out


def alter(im):
    """The kinds of damage and loss that recovered pictures show."""
    from PIL import Image, ImageEnhance, ImageFilter

    im = im.convert("RGB")
    w, h = im.size

    def jpeg(m, q=90):
        b = io.BytesIO()
        m.save(b, "JPEG", quality=q)
        return b.getvalue()

    small = im.copy()
    small.thumbnail((64, 64))
    tiny = im.copy()
    tiny.thumbnail((160, 160))
    whole = jpeg(im)
    return {
        "thumb64": jpeg(small), "thumb160": jpeg(tiny), "blur": jpeg(im.filter(ImageFilter.GaussianBlur(max(w, h) / 120))), "jpeg8": jpeg(im, 8),
        "dark": jpeg(ImageEnhance.Brightness(im).enhance(0.25)), "gray": jpeg(im.convert("L")), "rot90": jpeg(im.transpose(Image.Transpose.ROTATE_90)),
        "crop": jpeg(im.crop((w // 4, h // 4, w - w // 4, h - h // 4))), "cut50": whole[: len(whole) // 2], "cut20": whole[: len(whole) // 5],
    }


def strange(rng):
    """Pictures of nothing. Any specific label for one of these is wrong."""
    import numpy as np
    from PIL import Image, ImageDraw

    n = np.random.default_rng(SEED)
    out = {}
    for i in range(6):
        out[f"noise{i}"] = Image.fromarray(n.integers(0, 256, (400, 500, 3), np.uint8))
        out[f"flat{i}"] = Image.new("RGB", (400, 300), tuple(rng.randrange(256) for _ in range(3)))
        a, b = n.integers(0, 256, 3), n.integers(0, 256, 3)
        t = np.linspace(0, 1, 500)[None, :, None]
        out[f"gradient{i}"] = Image.fromarray(np.repeat((a * (1 - t) + b * t).astype(np.uint8), 300, 0))
        im = Image.new("RGB", (400, 400), "white")
        d = ImageDraw.Draw(im)
        for _ in range(12):
            x, y = rng.randrange(400), rng.randrange(400)
            d.ellipse((x, y, x + rng.randrange(10, 120), y + rng.randrange(10, 120)), fill=tuple(rng.randrange(256) for _ in range(3)))
        out[f"shapes{i}"] = im
        out[f"soft{i}"] = Image.fromarray(n.integers(0, 256, (5, 6, 3), np.uint8)).resize((600, 500), Image.Resampling.BICUBIC)
    return out


def build():
    from PIL import Image

    lock = json.loads(LOCK.read_text())
    files, rows = ROOT / "files", []
    rng = random.Random(SEED)

    def add(group, name, data, split=None, **truth):
        path = files / group / name
        path.parent.mkdir(parents=True, exist_ok=True)
        if isinstance(data, Path):
            if not path.exists():
                os.link(data, path)
        else:
            path.write_bytes(data)
        # A third of the sources tune the rules. The hash of the name decides.
        source = truth.get("source", f"{group}/{name}")
        split = split or ("tune" if int(digest(source.encode())[:8], 16) % 3 == 0 else "held")
        rows.append(dict(path=str(path.relative_to(ROOT)), group=group, split=split, **truth))
        return rows[-1]

    c = coco()
    cats = {k["id"]: k["name"] for k in c["categories"]}
    info = {f"{i['id']:012}": i for i in c["images"]}
    boxes = defaultdict(list)
    for a in c["annotations"]:
        boxes[f"{a['image_id']:012}"].append(dict(name=cats[a["category_id"]], box=a["bbox"], area=a["area"], crowd=a["iscrowd"]))
    base = []
    for i in lock["singles"]["coco"]:
        r = add("coco", i + ".jpg", single("coco", i), objects=boxes[i], size=[info[i]["width"], info[i]["height"]])
        base.append(r)
    labels = openimages()
    for i in lock["singles"]["oi"]:
        base.append(add("oi", i + ".jpg", single("oi", i), yes=labels[i][0], no=labels[i][1]))
    for i in lock["singles"]["places"]:
        add("places", i.replace("/", "__") + ".jpg", single("places", i), scene=i.rsplit("/", 1)[0])
    for i in lock["singles"]["web"]:
        add("web", i + ".png", single("web", i), kind="website")
    names = (DATA / "imagenetv2-names.txt").read_text().splitlines()
    with tarfile.open(DATA / "imagenetv2-0.tar") as t:
        by = defaultdict(list)
        for n in t.getnames():
            if n.endswith(".cls"):
                by[int(t.extractfile(n).read())].append(n[:-4])
        for k in sorted(by):
            for n in rng.sample(sorted(by[k]), 2):
                add("imagenet", n + ".webp", t.extractfile(n + ".webp").read(), index=k, word=names[k])
    for i, b, k in parquet("rvl-test.parquet", 160, rng, "label", 10):
        im = Image.open(io.BytesIO(b))
        o = io.BytesIO()
        im.convert("L").save(o, "PNG")
        add("rvl", f"{i}.png", o.getvalue(), kind=RVL[k])
    for group, name, kind in (("diagram", "ai2d-0.parquet", "diagram"), ("chart", "chartqa-test.parquet", "chart"), ("app", "rico-test-0.parquet", "app")):
        for i, b, _ in parquet(name, 60, rng):
            add(group, f"{i}." + ("png" if b[:4] == b"\x89PNG" else "jpg"), b, kind=kind)
    for split in ("tune", "held"):
        pool = [r for r in base if r["split"] == split]
        for r in rng.sample(pool, 40 if split == "tune" else 80):
            truth = {k: v for k, v in r.items() if k in ("objects", "yes", "no", "size")}
            with Image.open(ROOT / r["path"]) as im:
                for how, b in alter(im).items():
                    add("altered", Path(r["path"]).stem + "-" + how + ".jpg", b, split, source=r["path"], how=how, **truth)
    for n, im in strange(rng).items():
        o = io.BytesIO()
        im.save(o, "PNG")
        add("strange", n + ".png", o.getvalue())
    # Earlier milestones' files. Nobody has labelled these.
    for group, folder in (("webp-m3a", "webp-m3a"), ("web-m4a", "web")):
        for p in sorted((REPO / ".m3-ocr/files" / folder).glob("*")):
            add(group, p.name, p, "coverage")
    (ROOT / "manifest.json").write_text(json.dumps(rows))
    count = defaultdict(int)
    for r in rows:
        count[r["group"], r["split"]] += 1
    print(dict(count))


if __name__ == "__main__":
    globals()[sys.argv[1]]()
