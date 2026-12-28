"""Scores shared by the fusion evaluation. No file text is ever printed.

A name is compared with a page's known headings after removing what a naming
policy may add on purpose: a trailing date, the page's own reference and the
words for a kind of document. All methods get the same treatment.
"""

import re
import sys
import unicodedata
from collections import Counter
from pathlib import Path

HERE = Path(__file__).resolve().parent
sys.path.insert(0, str(HERE.parent / "vision"))
EDGE = re.compile(r"^\W+|\W+$")


def tokens(text):
    """The same words as evaluation/ocr/score.py."""
    out = []
    for w in unicodedata.normalize("NFKC", text).casefold().replace("’", "'").split():
        if w := EDGE.sub("", w):
            out.append(w)
    return out


KINDS = set("invoice receipt facture form letter statement memorandum report slide table chart diagram map screenshot website app software spreadsheet poster logo newspaper resume book cover advertisement questionnaire agenda minutes certificate contract purchase order floor plan source code".split())
DATE = re.compile(r"-?\b(?:19|20)\d\d-\d\d-\d\d\b")


def words(text):
    return tokens(re.sub(r"[-_&'’.,/()]", " ", text))


def core(name, heading, reference=""):
    want = set(words(heading))
    drop = set(words(reference or ""))
    return [w for w in words(DATE.sub("", name)) if w in want or w not in KINDS and w not in drop]


def matches(name, heading, reference=""):
    a, b = Counter(core(name, heading, reference)), Counter(words(heading))
    hit = (a & b).total()
    return hit >= 0.6 * b.total() and hit >= 0.5 * max(1, a.total()) and hit > 0


def supported(name, text):
    """Share of a name's words that are really on the page."""
    a, b = [w for w in words(name) if w not in KINDS], set(words(text))
    return sum(w in b for w in a) / len(a) if a else 1.0
