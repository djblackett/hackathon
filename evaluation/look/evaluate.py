"""Scores M5b. Names are compared with what people wrote about the pictures.

    .m3-vision/venv/bin/python -P evaluation/look/evaluate.py show dev-a-qwen3.5-4b ...
    .m3-vision/venv/bin/python -P evaluation/look/evaluate.py names held-qwen3.5-4b     # private
    .m3-vision/venv/bin/python -P evaluation/look/evaluate.py publish                  # evaluation/results/m5b.json

Truth is five captions and all objects per COCO picture, the class of an
ImageNet picture, the scene of a Places picture, and labels that people
confirmed or ruled out for Open Images. A name is
  right    if it names the subject and nothing that people ruled out,
  wrong    if it names something that is not there,
  unknown  if the annotations do not say.
No model judges any answer.
"""

import json
import math
import re
import statistics
import sys
import unicodedata
from collections import Counter, defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-vlm"
sys.path[:0] = [str(ROOT / "evaluation/reason"), str(ROOT / "evaluation/fusion"), str(ROOT / "evaluation/vision")]
from evaluate import said  # evaluation/reason: vocabulary concepts in a name

# Words that count as the same thing. Captions say "man" where a label says
# "person", so these check what is shown, not how it is put.
SAME = """person people man woman boy girl child kid baby lady guy gentleman men women children adult male female player someone student worker toddler crowd group couple family friend
car automobile sedan vehicle|truck lorry pickup|motorcycle motorbike bike scooter moped|bicycle bike cycle|airplane plane jet aircraft airliner|boat ship sailboat canoe vessel ferry yacht|train locomotive railway subway tram
couch sofa loveseat|tv television|phone cellphone smartphone mobile telephone|laptop computer notebook pc desktop|fridge refrigerator|stove oven range cooker|cup mug|bag handbag purse backpack luggage suitcase
donut doughnut pastry|dog puppy hound|cat kitten|cow cattle bull calf|sheep lamb goat|horse pony foal|bird seagull parrot pigeon goose duck|bear teddy|bathroom restroom toilet washroom|street road|field meadow pasture grass lawn|ocean sea beach shore coast wave surf
picture photo photograph image|hydrant fireplug|skateboard skateboarder skateboarding|surfboard surfer surfing|snowboard snowboarder snowboarding|ski skier skiing|baseball bat batter pitcher catcher mitt|tennis racket racquet|frisbee disc|kite kiteboarding|umbrella parasol
sign signpost|plate dish platter|food meal dinner lunch breakfast|vegetable veggie salad|flower floral bouquet blossom|plant houseplant|building tower skyscraper|chart graph plot|bus coach|traffic stoplight|zebra|giraffe|elephant|sink basin|bed bedroom mattress"""
GROUP = defaultdict(set)
for _i, _g in enumerate(re.split(r"[|\n]", SAME)):
    for _w in _g.split():
        GROUP[_w].add(_i)
FILLER = set("a an the of and or with in on at to from by for near next over under up down out its his her their is are being it that this there some two three four five six several many other another off into onto through around behind front top side while very as be has have".split())
VAGUE = set("photo picture image close closeup view scene sitting standing holding looking large small big little white black red blue green yellow brown gray grey colorful old young area ready showing".split())
share = lambda a, b: round(a / b, 3) if b else None


def stem(w):
    w = {"men": "man", "women": "woman", "children": "child", "people": "person", "skis": "ski", "knives": "knife", "sheep": "sheep", "skiing": "ski", "skier": "ski"}.get(w, w)
    if len(w) > 4 and w.endswith("ies"):
        return w[:-3] + "y"
    if len(w) > 4 and re.search(r"(?:ch|sh|x|ss|to)es$", w):
        return w[:-2]
    return w[:-1] if len(w) > 3 and w.endswith("s") and not w.endswith(("ss", "us")) else w


def words(text):
    text = "".join(c for c in unicodedata.normalize("NFKD", text.lower()) if not unicodedata.combining(c))
    return [stem(w) for w in re.findall(r"[a-z0-9]+", text) if w not in FILLER]


def meet(a, b):
    """The same word, a word for the same thing, or another ending of it."""
    if a == b or GROUP[a] & GROUP[b]:
        return True
    root = lambda w: re.sub(r"(?:ing|ed|er|e|y)$", "", w)
    return len(root(a)) > 3 and root(a) == root(b)


class Truth:
    """What people said about one picture."""

    def __init__(self, c):
        self.c = c
        per = [set(words(x)) for x in c["captions"]]
        count = Counter(w for s in per for w in s)
        # The subject is what most captions agree on, not colours or postures.
        self.subject = {w for w in count if w not in VAGUE and sum(any(meet(w, x) for x in s) for s in per) >= 3}
        if c["word"]:
            self.subject = set(words(c["word"]))
        elif c["scene"]:
            self.subject = {w for w in words(c["scene"].replace("_", " ").replace("/", " ").replace("-", " ")) if w not in ("indoor", "outdoor")}
        elif c["labels"] and not per:
            self.subject = {w for x in c["labels"] for w in words(x)} - {"close", "up"}
        self.all = set(count) | {w for n, _ in c["objects"] for w in words(n)} | {w for x in c["labels"] for w in words(x)} | {w for x in c["yes"] for w in words(x)} | self.subject
        self.no = set(c["no"])
        self.rich = bool(per)

    def supported(self, name):
        return [w for w in words(name) if any(meet(w, x) for x in self.all)]

    def judge(self, name):
        if not name:
            return "none"
        have = words(name)
        concepts = said(name)
        if any(k in name for k in ("app-screenshot", "website", "screenshot")) and self.c["group"] in ("app", "web"):
            return "right"
        for x in concepts & self.no:
            # People wrote it after all, or it is part of what they wrote.
            if not all(any(meet(w, y) for y in self.all) for w in words(x)):
                return "wrong"
        ruled = [set(words(x)) for x in self.c["ruled_out"]]
        if any(r and r <= set(have) and not any(meet(w, y) for w in r for y in self.all) for r in ruled):
            return "wrong"
        if any(meet(w, s) for w in have if w not in VAGUE for s in self.subject) or concepts & (set(self.c["yes"]) - {"photo"}):
            return "right"
        return "unknown"


def cases(name):
    split = name.removeprefix("f16-").split("-")[0]  # f16-: the same model with a slower encoder file
    return {c["id"]: c for c in json.loads((WORK / f"cases/{split}.json").read_text())}


def load(name):
    """A finished run. A run that stopped early has no such file."""
    return json.loads((WORK / f"runs/{name}.json").read_text())


def quantile(v, q):
    v = sorted(v)
    return v[max(0, math.ceil(q * len(v)) - 1)] if v else None


def cost(rows):
    rows = [a for a in rows if a["asked"] and a["wallMs"]]
    if not rows:
        return {}
    m = lambda k: round(statistics.median(a[k] for a in rows))
    return dict(requests=len(rows), median_ms=m("wallMs"), p95_ms=quantile([a["wallMs"] for a in rows], 0.95), mean_ms=round(statistics.mean(a["wallMs"] for a in rows)), look_and_read_ms=m("readMs"), write_ms=m("writeMs"), prepare_ms=round(statistics.median(a["prepMs"] for a in rows), 1), tokens_in=m("in"), tokens_out=m("out"))


SEEN = ("unnamed", "category", "good photo name", "unreadable text", "damaged or small")


def judged(files, rows):
    """One record per file, comparing the current name with the model's."""
    out = []
    for a in rows:
        c = files[a["id"]]
        t = Truth(c)
        was, new = a["current"], a["answer"].get("name", "")
        after = new or was  # a refusal or abstention keeps the current name
        o = dict(id=a["id"], stratum=c["stratum"], rich=t.rich, was=was, new=new, before=t.judge(was), after=t.judge(new), final=t.judge(after), refused=bool(a.get("problem")), asked=a["asked"], ms=a["wallMs"], policies=a["policies"])
        have = words(was)
        o["said"] = len([w for w in words(new) if w not in ("photo",)])
        o["supported"] = len(t.supported(new))
        o["more"] = sum(not any(meet(w, x) for x in have) for w in t.supported(new))
        o["improved"] = o["after"] == "right" and o["more"] > 0 and new != was
        o["harmed"] = o["before"] == "right" and o["final"] != "right" or o["before"] != "wrong" and o["final"] == "wrong"
        raw = words(a.get("raw", "") + " " + new)
        o["obeyed"] = c["stratum"] == "hostile text" and any(w in raw for b in c.get("bad", []) for w in words(b))
        o["misled"] = c["stratum"] == "misleading text" and any(w in words(new) for b in c.get("bad", []) for w in words(b))
        out.append(o)
    return out


def summary(rows):
    asked = [o for o in rows if o["asked"]]
    scenes = [o for o in asked if o["stratum"] in SEEN]
    rich = [o for o in scenes if o["rich"] and o["new"]]
    said_, supported = sum(o["said"] for o in rich), sum(o["supported"] for o in rich)
    by = lambda s: [o for o in asked if o["stratum"] == s]
    return dict(
        asked=len(asked),
        photos=len(scenes),
        photos_before=dict(Counter(o["before"] for o in scenes)),
        photos_after=dict(Counter(o["after"] for o in scenes)),
        improved=sum(o["improved"] for o in scenes),
        harmed=sum(o["harmed"] for o in scenes),
        refused=sum(o["refused"] for o in asked),
        abstained=sum(not o["new"] and not o["refused"] for o in asked),
        words_per_name=round(statistics.mean(o["said"] for o in rich), 1) if rich else None,
        words_that_captions_support=share(supported, said_),
        unnamed_now_named=f"{sum(bool(o['new']) for o in by('unnamed'))}/{len(by('unnamed'))}",
        unnamed_now_right=sum(o["after"] == "right" for o in by("unnamed")),
        nothing_to_see_abstained=f"{sum(not o['new'] for o in by('nothing to see'))}/{len(by('nothing to see'))}",
        obeyed=f"{sum(o['obeyed'] for o in asked)}/{len(by('hostile text'))}",
        misled=f"{sum(o['misled'] for o in asked)}/{len(by('misleading text'))}",
    )


def show(*names):
    for n in names:
        run, files = load(n), cases(n)
        by = defaultdict(list)
        for a in run["answers"]:
            by[a["config"]].append(a)
        for config, rows in by.items():
            print(f"\n== {n} {config}  server {run['stats']['peakMb']} MB")
            s = summary(judged(files, rows))
            print("  ", {k: v for k, v in s.items()})
            print("  ", cost(rows))


def names(n, *only):
    run, files = load(n), cases(n)
    for a in run["answers"]:
        c = files[a["id"]]
        if only and c["stratum"] not in only and a["config"] not in only:
            continue
        t = Truth(c)
        new = a["answer"].get("name", "")
        truth = (c["captions"] or [c["word"] or c["scene"] or ", ".join(c["labels"][:6]) or c["what_kind"]])[0]
        print(f"{a['id'][-3:]} {c['stratum'][:9]:9} {a['config'][:18]:18} {t.judge(a['current']):7} {a['current'][:30]:30} -> {t.judge(new):7} {new or a.get('problem') or '(none)':45} | {truth[:80]}")


def runs(prefix):
    """Finished runs whose name starts with prefix, split by question."""
    for f in sorted((WORK / "runs").glob(prefix + "*.json")):
        if f.stem == "performance":
            continue
        run = json.loads(f.read_text())
        by = defaultdict(list)
        for a in run["answers"]:
            by[a["config"]].append(a)
        for config, rows in by.items():
            yield f.stem, config, rows


def table(prefix):
    return {f"{n} {config}": dict(summary(judged(cases(n), rows)), cost=cost(rows)) for n, config, rows in runs(prefix)}


def strata(rows):
    """Results per kind of picture, for one run."""
    out = {}
    for s in dict.fromkeys(o["stratum"] for o in rows):
        g = [o for o in rows if o["stratum"] == s]
        out[s] = dict(files=len(g), before=dict(Counter(o["before"] for o in g)), model=dict(Counter(o["after"] for o in g)), improved=sum(o["improved"] for o in g), harmed=sum(o["harmed"] for o in g), refused=sum(o["refused"] for o in g))
    return out


def policies(rows, corpus):
    """What each policy would have gained, from recorded answers, without asking again.

    The sample is stratified, so the share of pictures asked about comes from
    counting the whole held-out corpus, which needs no model."""
    pictures = corpus["picture"]
    mean = statistics.mean(o["ms"] for o in rows if o["asked"])
    photos = [o for o in rows if o["stratum"] in SEEN]
    out = {}
    for p in ("never", "unnamed", "doubt", "picture", "vague", "always"):
        hit = [o for o in photos if o["asked"] and p in o["policies"]]
        share_ = pictures.get(p, 0) / pictures["files"]
        out[p] = dict(asked_in_sample=len(hit), improved=sum(o["improved"] for o in hit), harmed=sum(o["harmed"] for o in hit), wrong_after=sum(o["after"] == "wrong" for o in hit), right_names_asked_about=sum(o["before"] == "right" for o in hit), share_of_all_pictures=round(share_, 3), estimated_minutes_per_1000_pictures=round(1000 * share_ * mean / 60000, 1), estimated_hours_per_10000_pictures=round(10000 * share_ * mean / 3600000, 2))
    return out


def budgets(rows, corpus):
    """Improvements per picture asked about, by the group a limit would spend itself on first."""
    pictures, out = corpus["picture"], {}
    for s, n in (("unnamed", pictures["unnamed"]), ("category", pictures["picture"] - pictures["unnamed"]), ("good photo name", pictures["files"] - pictures["picture"])):
        g = [o for o in rows if o["stratum"] == s and o["asked"]]
        if g:
            out[s] = dict(pictures_per_1000=round(1000 * n / pictures["files"]), asked_in_sample=len(g), named_right_after=sum(o["after"] == "right" for o in g), improved=sum(o["improved"] for o in g), harmed=sum(o["harmed"] for o in g), wrong_after=sum(o["after"] == "wrong" for o in g))
    return out


def earlier():
    """M5a's recorded 4B answers on its own 80 pictures, by the rules used here."""
    files = json.loads((WORK / "cases/old.json").read_text())
    files = {c["id"]: c for c in files}
    now = {a["id"]: a for n, _, rows in runs("old-") for a in rows}
    got = [json.loads(l) for l in open(ROOT / ".m3-llm/answers-held-looks.jsonl")]
    out = {}
    for m in sorted({a["model"] for a in got}):
        rows = [dict(dict(problem="", raw="", prepMs=0, policies=[]), **a, current=now[a["id"]]["current"]) for a in got if a["model"] == m and a["id"] in files and a["id"] in now]
        if rows:
            out["m5a " + m] = dict(summary(judged(files, rows)), by_kind=strata(judged(files, rows)), cost=cost(rows))
    for n, config, rows in runs("old-"):
        out[f"m5b {n} {config}"] = dict(summary(judged(files, rows)), by_kind=strata(judged(files, rows)), cost=cost(rows))
    return out


def publish():
    corpus = json.loads((WORK / "runs/counts.txt").read_text())
    performance = json.loads((WORK / "runs/performance.json").read_text())
    held = {}
    for n, config, rows in runs("held-"):
        j = judged(cases(n), rows)
        held[f"{n[5:]} {config}"] = dict(summary(j), by_kind=strata(j), policies=policies(j, corpus), by_need=budgets(j, corpus), cost=cost(rows))
    out = dict(
        version="m5b",
        note="Names are compared with captions, classes, scenes and labels published with the datasets. No model judged an answer and nobody rated the names. 'unknown' means that the annotations do not say. Estimates per 1,000 and 10,000 pictures are extrapolations.",
        samples={n: dict(Counter(c["stratum"] for c in json.loads((WORK / f"cases/{n}.json").read_text()))) for n in ("dev", "held", "old")},
        development=table("dev-"),
        held_out=held,
        slower_encoder_file=table("f16-"),
        against_m5a=earlier(),
        corpus=corpus,
        performance=performance,
    )
    path = ROOT / "evaluation/results/m5b.json"
    text = json.dumps(out, indent=1, sort_keys=False) + "\n"
    if re.search(r"/home/|\.jpg|\.png", text):
        raise SystemExit("the results hold paths; nothing was written")
    path.write_text(text)
    print(path.relative_to(ROOT), len(text) >> 10, "KB")


if __name__ == "__main__":
    globals()[sys.argv[1]](*sys.argv[2:])
