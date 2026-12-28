"""Text recognition scores that do not depend on one engine's line breaks.

Words are compared without case and outer punctuation. Accents count. Word
recall and precision ignore order. CER and WER sort both sides into rows by
position with the same rule, so a different block order is not an error, but
text missing from the annotation still is.
"""

import re
import unicodedata
from collections import Counter

EDGE = re.compile(r"^\W+|\W+$")


def tokens(text):
    out = []
    for w in unicodedata.normalize("NFKC", text).casefold().replace("’", "'").split():
        if w := EDGE.sub("", w):
            out.append(w)
    return out


def rows(items):
    """Group boxes into rows by vertical centre, then sort by left edge."""
    items = sorted((i for i in items if i["text"].strip()), key=lambda i: i["box"][1] + i["box"][3])
    out = []
    for i in items:
        mid, h = (i["box"][1] + i["box"][3]) / 2, max(1, i["box"][3] - i["box"][1])
        if out and abs(mid - out[-1][0]) < 0.5 * min(h, out[-1][1]):
            out[-1][2].append(i)
        else:
            out.append((mid, h, [i]))
    return " ".join(i["text"] for _, _, r in out for i in sorted(r, key=lambda i: i["box"][0]))


def covered(a, others):
    """Share of box a that the other boxes cover, sampled on a small grid."""
    x0, y0, x1, y1 = a
    near = [b for b in others if b[0] < x1 and b[2] > x0 and b[1] < y1 and b[3] > y0]
    if not near:
        return 0.0
    hit = 0
    for i in range(8):
        for j in range(4):
            x, y = x0 + (i + 0.5) * (x1 - x0) / 8, y0 + (j + 0.5) * (y1 - y0) / 4
            hit += any(b[0] <= x <= b[2] and b[1] <= y <= b[3] for b in near)
    return hit / 32


def compare(truth, found, distance=True):
    """Counts for one picture. Sum them over files, then call summary."""
    t, f = Counter(w for i in truth for w in tokens(i["text"])), Counter(w for i in found for w in tokens(i["text"]))
    c = Counter(files=1, truth=t.total(), found=f.total(), hit=(t & f).total())
    tb, fb = [i["box"] for i in truth], [i["box"] for i in found if i["text"].strip()]
    c["truth_boxes"], c["found_boxes"] = len(tb), len(fb)
    c["truth_covered"] = sum(covered(b, fb) >= 0.5 for b in tb)
    c["found_covered"] = sum(covered(b, tb) >= 0.5 for b in fb)
    if distance and truth:
        from rapidfuzz.distance import Levenshtein

        a, b = tokens(rows(truth)), tokens(rows(found))
        c["chars"], c["words"] = len(" ".join(a)), len(a)
        c["char_errors"] = Levenshtein.distance(" ".join(a), " ".join(b))
        c["word_errors"] = Levenshtein.distance(a, b)
    return c


def summary(c):
    r = lambda n, d: round(c[n] / c[d], 4) if c[d] else None
    p, q = r("hit", "found") or 0, r("hit", "truth") or 0
    return dict(files=c["files"], word_recall=r("hit", "truth"), word_precision=r("hit", "found"), word_f1=round(2 * p * q / (p + q), 4) if p + q else 0.0,
                cer=r("char_errors", "chars"), wer=r("word_errors", "words"), detection_recall=r("truth_covered", "truth_boxes"), detection_precision=r("found_covered", "found_boxes"))
