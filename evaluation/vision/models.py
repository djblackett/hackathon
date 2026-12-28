"""Candidate models behind one function: pictures in, raw arrays out.

    PY=.m3-vision/venv/bin/python       # onnxruntime-gpu, tokenizers, pillow, numpy
    $PY -P evaluation/vision/models.py NAME[,NAME] [cuda|cpu]

Writes .m3-vision/cache/NAME.npz with one row per manifest entry. Nothing here
interprets the results. Preprocessing follows each model's published settings.
"""

import json
import sys
import time
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

import numpy as np

ROOT = Path(__file__).resolve().parents[2] / ".m3-vision"
MODELS, CACHE = ROOT / "models", ROOT / "cache"
DATA_NAMES = ROOT / "data/imagenetv2-names.txt"
CLIP = ((0.48145466, 0.4578275, 0.40821073), (0.26862954, 0.26130258, 0.27577711))
IMAGENET = ((0.485, 0.456, 0.406), (0.229, 0.224, 0.225))
HALF = ((0.5,) * 3, (0.5,) * 3)

# name: folder, file, side, shortest edge before the crop (0 stretches), filter, mean and deviation, output
EMBED = {
    "siglip2-b16": ("siglip2-b16-224", "vision_model", 224, 0, "BILINEAR", HALF, "pooler_output"),
    "siglip2-b32": ("siglip2-b32-256", "vision_model", 256, 0, "BILINEAR", HALF, "pooler_output"),
    "clip-b32": ("clip-b32", "vision_model", 224, 224, "BICUBIC", CLIP, "image_embeds"),
    "tinyclip-8m": ("tinyclip-8m", "vision_model", 224, 224, "BICUBIC", CLIP, "image_embeds"),
}
CLASSIFY = {
    "mobilenetv4": ("mobilenetv4", "model", 224, 256, "BICUBIC", IMAGENET, "logits"),
    "efficientnet-b0": ("efficientnet-b0", "model", 224, 256, "BICUBIC", IMAGENET, None),
    "places-r18": ("places-r18", "model", 224, 256, "BILINEAR", IMAGENET, None),
}
DETECT = {"dfine-n": 640, "rfdetr-n": 384, "ssd-mobilenet": 300, "yolox-tiny": 416}
for _k, _v in list(EMBED.items()):
    for _q in ("fp16", "int8", "q4"):
        EMBED[f"{_k}:{_q}"] = (_v[0], f"{_v[1]}_{_q}", *_v[2:])


def load(path):
    """RGB on white, upright. Truncated files give what can be read."""
    from PIL import Image, ImageFile, ImageOps

    ImageFile.LOAD_TRUNCATED_IMAGES = True
    try:
        with Image.open(path) as im:
            im = ImageOps.exif_transpose(im)
            if im.mode in ("RGBA", "LA", "PA") or "transparency" in im.info:
                im = im.convert("RGBA")
                im = Image.alpha_composite(Image.new("RGBA", im.size, "white"), im)
            return im.convert("RGB")
    except Exception:
        return Image.new("RGB", (64, 64), "gray")


def prepare(im, side, edge, how, norm):
    from PIL import Image

    how = getattr(Image.Resampling, how)
    if edge:
        k = edge / min(im.size)
        im = im.resize((max(side, round(im.width * k)), max(side, round(im.height * k))), how)
        x, y = (im.width - side) // 2, (im.height - side) // 2
        im = im.crop((x, y, x + side, y + side))
    else:
        im = im.resize((side, side), how)
    a = np.asarray(im, np.float32) / 255
    return ((a - np.float32(norm[0])) / np.float32(norm[1])).transpose(2, 0, 1)


def session(path, device="cuda", threads=0, **more):
    import onnxruntime as ort

    ort.set_default_logger_severity(3)
    o = ort.SessionOptions()
    o.intra_op_num_threads = threads
    p = ["CPUExecutionProvider"]
    if device == "cuda":
        ort.preload_dlls()
        p = [("CUDAExecutionProvider", {"arena_extend_strategy": "kSameAsRequested", **more})] + p
    s = ort.InferenceSession(str(path), o, providers=p)
    if device == "cuda" and "CUDAExecutionProvider" not in s.get_providers():
        raise RuntimeError("CUDA is not in use")
    return s


def simple(name):
    folder, file, side, edge, how, norm, output = {**EMBED, **CLASSIFY}[name]
    fixed = name in ("efficientnet-b0", "places-r18")  # exported for one picture at a time

    def run(s, pictures):
        x = np.stack([prepare(im, side, edge, how, norm) for im in pictures])
        if s.get_inputs()[0].type == "tensor(float16)":
            x = x.astype(np.float16)
        i = s.get_inputs()[0].name
        batches = [x[k : k + 1] for k in range(len(x))] if fixed else [x]
        y = np.concatenate([s.run([output] if output else None, {i: b})[0] for b in batches]).astype(np.float32)
        return dict(out=y)

    return MODELS / folder / (file + ".onnx"), run


def detector(name):
    side = DETECT[name]

    def keep(score, label, box):
        """The 30 best boxes: score, COCO class index and x0 y0 x1 y1 as fractions."""
        best = np.argsort(-score)[:30]
        out = np.zeros((30, 6), np.float32)
        out[: len(best)] = np.concatenate([score[best, None], label[best, None], box[best]], 1)
        return out

    def corners(b):
        return np.concatenate([b[:, :2] - b[:, 2:] / 2, b[:, :2] + b[:, 2:] / 2], 1)

    # The 91-class numbering has gaps where categories were dropped.
    gaps = [i for i in range(1, 91) if i not in (12, 26, 29, 30, 45, 66, 68, 69, 71, 83)]
    dense = np.full(92, -1)
    dense[gaps] = np.arange(80)

    def run(s, pictures):
        from PIL import Image

        if name == "ssd-mobilenet":
            rows = []
            for im in pictures:
                box, label, score, n = s.run(["detection_boxes", "detection_classes", "detection_scores", "num_detections"], {"inputs": np.asarray(im)[None]})
                n = int(n[0])
                rows.append(keep(score[0, :n], dense[label[0, :n].astype(int)], box[0, :n][:, [1, 0, 3, 2]]))
            return dict(out=np.stack(rows))
        if name == "yolox-tiny":
            rows = []
            for im in pictures:
                k = side / max(im.size)
                w, h = round(im.width * k), round(im.height * k)
                x = np.full((side, side, 3), 114, np.float32)
                x[:h, :w] = np.asarray(im.resize((w, h), Image.Resampling.BILINEAR))[:, :, ::-1]
                y = s.run(None, {"images": x.transpose(2, 0, 1)[None]})[0][0]
                grid = np.concatenate([np.stack(np.meshgrid(np.arange(side // t), np.arange(side // t)), -1).reshape(-1, 2) for t in (8, 16, 32)])
                step = np.concatenate([np.full((side // t) ** 2, t) for t in (8, 16, 32)])[:, None]
                b = corners(np.concatenate([(y[:, :2] + grid) * step, np.exp(y[:, 2:4]) * step], 1)) / [w, h, w, h]
                p = y[:, 5:] * y[:, 4:5]
                rows.append(keep(*suppress(p.max(1), p.argmax(1), b)))
            return dict(out=np.stack(rows))
        x = np.stack([np.asarray(im.resize((side, side), Image.Resampling.BILINEAR), np.float32).transpose(2, 0, 1) / 255 for im in pictures])
        if name == "rfdetr-n":
            x = (x - np.float32(IMAGENET[0])[:, None, None]) / np.float32(IMAGENET[1])[:, None, None]
        y = dict(zip([o.name for o in s.get_outputs()], s.run(None, {"pixel_values": x})))
        p = 1 / (1 + np.exp(-y["logits"].astype(np.float32)))
        if p.shape[2] > 80:
            p = p[:, :, gaps]
        return dict(out=np.stack([keep(a.max(1), a.argmax(1), corners(b)) for a, b in zip(p, y["pred_boxes"])]))

    return MODELS / name / "model.onnx", run


def suppress(score, label, box, least=0.05, overlap=0.45):
    keep, order = [], [i for i in np.argsort(-score) if score[i] > least]
    while order:
        i = order.pop(0)
        keep.append(i)

        def iou(j):
            a, b = box[i], box[j]
            w, h = min(a[2], b[2]) - max(a[0], b[0]), min(a[3], b[3]) - max(a[1], b[1])
            inter = max(0, w) * max(0, h)
            return inter / ((a[2] - a[0]) * (a[3] - a[1]) + (b[2] - b[0]) * (b[3] - b[1]) - inter + 1e-9)

        order = [j for j in order if label[j] != label[i] or iou(j) < overlap]
    return score[keep], label[keep], box[keep]


def candidate(name):
    return detector(name) if name in DETECT else simple(name)


def embed_text(name, texts, device="cuda"):
    """Unit vectors for prompts, plus the model's own scale and bias."""
    from tokenizers import Tokenizer

    folder = MODELS / EMBED[name][0]
    t = Tokenizer.from_file(str(folder / "tokenizer.json"))
    t = t.compile() if hasattr(t, "compile") else t  # tokenizers 1.0 renamed this
    long, pad = (64, 0) if name.startswith("siglip2") else (77, 49407)
    if name.startswith("siglip2"):
        texts = [s.lower() for s in texts]
    ids = np.full((len(texts), long), pad, np.int64)
    for row, s in zip(ids, texts):
        found = t.encode(s).ids
        found = found[: long - 1] + found[-1:] if len(found) > long else found
        row[: len(found)] = found
    s = session(folder / "text_model.onnx", device)
    out = "pooler_output" if name.startswith("siglip2") else "text_embeds"
    y = np.concatenate([s.run([out], {"input_ids": ids[i : i + 64]})[0] for i in range(0, len(ids), 64)])
    return y / np.linalg.norm(y, axis=1, keepdims=True)


def manifest():
    return json.loads((ROOT / "manifest.json").read_text())


def main(names, device="cuda", batch=32):
    batch = int(batch)
    rows = manifest()
    CACHE.mkdir(exist_ok=True)
    for name in names.split(","):
        path, run = candidate(name)
        s = session(path, "cpu" if name == "ssd-mobilenet" else device)
        start, out = time.perf_counter(), []
        with ThreadPoolExecutor(10) as pool:
            for i in range(0, len(rows), batch):
                out.append(run(s, list(pool.map(lambda r: load(ROOT / r["path"]), rows[i : i + batch]))))
        np.savez(CACHE / (name.replace(":", "-") + ".npz"), **{k: np.concatenate([o[k] for o in out]) for k in out[0]})
        print(f"{name}: {len(rows)} pictures in {time.perf_counter() - start:.0f}s", flush=True)


if __name__ == "__main__":
    main(*sys.argv[1:])
