"""Preprocessing candidates. Each returns a picture and a map back to the
original coordinates. Only the ones that earned it were ported to Go."""

import numpy as np
from PIL import Image, ImageOps


def keep(box):
    return box


def scaled(im, f):
    im = im.convert("L")
    f = min(f, 4000 / max(im.size))
    out = im.resize((max(1, round(im.width * f)), max(1, round(im.height * f))), Image.BICUBIC if f > 1 else Image.BOX)
    return out, lambda b: [round(v / f) for v in b]


def cv(f):
    def run(im):
        import cv2

        return Image.fromarray(f(cv2, np.asarray(im.convert("L")))), keep

    return run


def stretch(im):
    return ImageOps.autocontrast(im.convert("L"), cutoff=1), keep


def flatten(cv2, a):
    """Divide by a blurred copy, which removes shadows and tinted paper."""
    k = max(a.shape) // 24 | 1
    ground = cv2.GaussianBlur(cv2.morphologyEx(a, cv2.MORPH_CLOSE, np.ones((15, 15), np.uint8)), (k, k), 0)
    return cv2.divide(a, ground, scale=255)


def adaptive(cv2, a):
    return cv2.adaptiveThreshold(a, 255, cv2.ADAPTIVE_THRESH_GAUSSIAN_C, cv2.THRESH_BINARY, 41, 15)


def otsu(cv2, a):
    return cv2.threshold(a, 0, 255, cv2.THRESH_BINARY + cv2.THRESH_OTSU)[1]


def sharpen(cv2, a):
    return cv2.addWeighted(a, 1.8, cv2.GaussianBlur(a, (0, 0), 2), -0.8, 0)


def clahe(cv2, a):
    return cv2.createCLAHE(2.0, (8, 8)).apply(a)


def angle(a):
    """Skew in degrees by projection profile, searched within 15 degrees."""
    import cv2

    f = 800 / max(a.shape)
    s = cv2.resize(a, None, fx=f, fy=f, interpolation=cv2.INTER_AREA) if f < 1 else a
    edge = np.abs(np.diff(s.astype(np.int16), axis=0)) > 40
    ys, xs = np.nonzero(edge)
    if len(ys) < 200:
        return 0.0
    best = (0, 0.0)
    for step, span in ((1.0, 15), (0.2, 1)):
        centre = best[1]
        for d in np.arange(centre - span, centre + span + 0.01, step):
            r = np.round(ys - xs * np.tan(np.radians(d))).astype(int)
            h = np.bincount(r - r.min())
            v = float((h.astype(float) ** 2).sum())
            if v > best[0]:
                best = (v, float(d))
    return best[1]


def deskew(im):
    im = im.convert("L")
    d = angle(np.asarray(im))
    if abs(d) < 0.4:
        return im, keep
    fill = int(np.median(np.asarray(im)))
    out = im.rotate(d, expand=True, fillcolor=fill, resample=Image.BICUBIC)
    a, w, h, W, H = np.radians(d), *im.size, *out.size

    def back(b):
        pts = [((x - W / 2) * np.cos(a) - (y - H / 2) * np.sin(a) + w / 2, (x - W / 2) * np.sin(a) + (y - H / 2) * np.cos(a) + h / 2) for x in b[::2] for y in b[1::2]]
        return [round(min(p[0] for p in pts)), round(min(p[1] for p in pts)), round(max(p[0] for p in pts)), round(max(p[1] for p in pts))]

    return out, back


def trim(im):
    """Cut dark scanner borders."""
    im = im.convert("L")
    a = np.asarray(im)
    ys, xs = np.nonzero(np.add.reduceat(a > 128, range(0, a.shape[0], 8), axis=0) > 0)
    rows, cols = np.nonzero((a > 128).mean(1) > 0.3)[0], np.nonzero((a > 128).mean(0) > 0.3)[0]
    if not len(rows) or not len(cols):
        return im, keep
    x, y = int(cols[0]), int(rows[0])
    return im.crop((x, y, int(cols[-1]) + 1, int(rows[-1]) + 1)), lambda b: [b[0] + x, b[1] + y, b[2] + x, b[3] + y]


FILTERS = {
    "none": lambda im: (im, keep),
    "gray": lambda im: (im.convert("L"), keep),
    "x2": lambda im: scaled(im, 2),
    "x1.5": lambda im: scaled(im, 1.5),
    "to1600": lambda im: scaled(im, 1600 / max(im.size)),
    "to2400": lambda im: scaled(im, 2400 / max(im.size)),
    "stretch": stretch,
    "clahe": cv(clahe),
    "flatten": cv(flatten),
    "adaptive": cv(adaptive),
    "otsu": cv(otsu),
    "sharpen": cv(sharpen),
    "x2+sharpen": lambda im: (sharpened := scaled(im, 2), (cv(sharpen)(sharpened[0])[0], sharpened[1]))[1],
    "median": cv(lambda cv2, a: cv2.medianBlur(a, 3)),
    "denoise": cv(lambda cv2, a: cv2.fastNlMeansDenoising(a, None, 12, 7, 15)),
    "invert": lambda im: (ImageOps.invert(im.convert("L")), keep),
    "deskew": deskew,
    "trim": trim,
}
