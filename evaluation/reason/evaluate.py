"""Scores M5a. Everything is replayed from recorded evidence and answers.

    .m3-vision/venv/bin/python -P evaluation/reason/evaluate.py subset     # choose the held-out files to ask about
    .m3-vision/venv/bin/python -P evaluation/reason/evaluate.py show dev-mini
    .m3-vision/venv/bin/python -P evaluation/reason/evaluate.py publish    # evaluation/results/m5a.json

A name is *right* only where a published title, dataset label or the owner's
rating says so. A new name whose words are all in the file is *supported*, and
nobody has checked whether it is better. No model judges any answer.
"""

import json
import random
import statistics
import sys
import unicodedata
from collections import Counter, defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-llm"
sys.path[:0] = [str(ROOT / "evaluation/fusion"), str(ROOT / "evaluation/vision")]
from score import KINDS, matches, words

POLICIES = ["never", "always", "unnamed", "vague", "doubt", "combined"]
CONNECT = set("the a an of and for to in on by with at from or as is are de la le les et des du e do da y el d l".split())
fold = lambda s: "".join(c for c in unicodedata.normalize("NFKD", s) if not unicodedata.combining(c))
share = lambda a, b: round(a / b, 3) if b else None


def load(name):
    split = name.split("-")[0]
    if not (WORK / f"cases/{split}-triage.jsonl").exists():
        split = "dev"
    files = {c["id"]: c for c in json.loads((WORK / f"cases/{name}.json").read_text())}
    marks = {}
    for l in open(WORK / f"cases/{split}-triage.jsonl"):
        t = json.loads(l)
        marks[t["id"]] = t
    return files, marks


def answers(name):
    out = {}
    path = WORK / f"answers-{name}.jsonl"
    for l in open(path) if path.exists() else ():
        a = json.loads(l)
        out[(a["model"], a["config"], a["id"])] = a
    return out


def said(name):
    """Vocabulary concepts that a name mentions, as internal/vision/mentions.go."""
    from truth import CONCEPTS

    stem = lambda w: w[:-1] if len(w) > 3 and w.endswith("s") and not w.endswith("ss") else w
    have = [stem(w) for w in words(name)]
    out = set()
    for c in CONCEPTS.values():
        if c.get("use"):
            continue
        run = [stem(w) for w in words(c["name"])]
        if run and any(have[i : i + len(run)] == run for i in range(len(have))):
            out.add(c["name"])
    return out


def judge(c, name):
    """right, wrong, or unknown, only from published truth."""
    if not name:
        return "none"
    if c["kind"] in ("page", "hostile"):
        return "right" if any(matches(fold(name), fold(h), fold(c["reference"])) for h in c["headings"]) else "wrong"
    if c["kind"] == "dispute" and c["group"] == "title is wrong" and said(c["title"]) & said(name) - set(c["yes"]):
        return "wrong"
    if c["kind"] in ("picture", "dispute"):
        s = said(name)
        return "wrong" if s & set(c["no"]) else "right" if s & set(c["yes"]) else "unknown"
    if c["kind"] == "native":
        g = c["rated"].get(name)
        return "unknown" if g is None else "right" if g == 4 else "weak" if g == 3 else "wrong"
    if c["kind"] == "fixture":
        have = set(words(name))
        if c["doubt"]:
            return "unknown"
        return "right" if all(any(set(words(w)) <= have for w in g) for g in c["want"]) and sum(set(words(w)) <= have for w in c["avoid"]) < 2 else "wrong"


def invented(c, name):
    """Words of a name that are nowhere in the page's published text. Reading
    errors count too, so compare methods, not the number itself."""
    text = set(words(fold(c.get("text", "") + " " + " ".join(c.get("headings", [])))))
    return [w for w in words(fold(name)) if w not in text and w not in KINDS and w not in CONNECT]


def keeps_title(c, name):
    """Most words of a published title are in the name, whatever else is."""
    have = set(words(fold(name)))
    return any(sum(w in have for w in ws) >= 0.6 * len(ws) for h in c.get("headings", []) if (ws := words(fold(h))))


def outcome(c, t, a):
    """What happens to one file if the answer replaced the current name."""
    was, new = t["suggest"], (a or {}).get("answer", {}).get("name", "")
    before, after = judge(c, was), judge(c, new or was)
    o = dict(before=before, after=after, asked=bool(a and a["asked"]), refused=bool(a and a.get("problem")), changed=bool(new and new != was))
    o["abstained"] = o["asked"] and not o["refused"] and not new
    o["fixed"] = after == "right" and before != "right"
    o["broken"] = before == "right" and after != "right"
    o["title_kept"] = o["broken"] and keeps_title(c, new)
    return o


def tally(rows):
    c = Counter()
    for o in rows:
        c["files"] += 1
        for k in ("asked", "refused", "abstained", "changed", "fixed", "broken", "title_kept"):
            c[k] += o[k]
        c["right_before"] += o["before"] == "right"
        c["right_after"] += o["after"] == "right"
    return dict(c)


def by_source(rows):
    """The same, counting a page and its altered copies once."""
    return {f"source_pages_{k}": len({c["page"] for c, o in rows if o[k]}) for k in ("fixed", "broken")}


def cost(used):
    """Medians over warm requests."""
    used = [a for a in used if a["asked"]]
    if not used:
        return {}
    m = lambda k: round(statistics.median(a[k] for a in used), 1)
    ms = sorted(a["wallMs"] for a in used)
    return dict(requests=len(used), tokens_in=m("in"), tokens_out=m("out"), read_ms=m("readMs"), write_ms=m("writeMs"), median_ms=round(ms[len(ms) // 2]), p95_ms=round(ms[len(ms) * 95 // 100]), mean_ms=round(sum(ms) / len(ms)))


def matrix(name, kinds=("page",)):
    """Every model and question on the files of one list."""
    files, marks = load(name)
    got = answers(name)
    out = {}
    for model, config in sorted({k[:2] for k in got}):
        mine = {i: got.get((model, config, i)) for i in files if (model, config, i) in got and files[i]["kind"] in kinds}
        groups = defaultdict(list)
        for i, a in mine.items():
            c, t = files[i], marks[i]
            o = outcome(c, t, a)
            for g in ("all", c.get("truth", c["kind"]), c.get("truth", c["kind"]) + ", " + t["verdict"]["case"]):
                groups[g].append(o)
        new = [(files[i], a["answer"]["name"]) for i, a in mine.items() if a["answer"].get("name") and a["answer"]["name"] != marks[i]["suggest"] and files[i]["kind"] == "page"]
        out[f"{model} {config}"] = dict(groups={g: tally(v) for g, v in sorted(groups.items())}, new_names=len(new), new_names_with_words_not_on_the_page=sum(bool(invented(c, n)) for c, n in new),
                                        refused_because=dict(Counter(a["problem"].split(": ")[-1] for a in mine.values() if a.get("problem"))), cost=cost(mine.values()))
    return out


def show(name):
    for k, v in matrix(name).items():
        print(f"\n{k}  {v['cost']}\n   new {v['new_names']}, with foreign words {v['new_names_with_words_not_on_the_page']}, refused {v['refused_because']}")
        for g, t in v["groups"].items():
            if "," not in g or t["fixed"] + t["broken"]:
                print(f"   {g:32} files {t['files']:3} right {t['right_before']:3} -> {t['right_after']:3}  fixed {t['fixed']:2} broken {t['broken']:2} (title kept {t['title_kept']:2}) abstained {t['abstained']:2} refused {t['refused']:2}")


def subset():
    """Held-out files to ask about, by situation. Each source page is used once
    per situation, so altered copies of one page cannot fill a group."""
    files, marks = load("held-all")
    rng = random.Random(51003)
    ids = sorted(files)
    rng.shuffle(ids)
    want = {("title", "good-name"): 25, ("title", "competing-names"): 30, ("title", "damaged"): 8, ("title", "uncertain-name"): 6, ("title", "noisy-text"): 6, ("sections", "good-name"): 5, ("sections", "competing-names"): 20}
    have, used = Counter(), set()
    pages, rest = [], []
    for i in ids:
        c, t = files[i], marks[i]
        case = t["verdict"]["case"]
        if c["kind"] == "page":
            key = (c["truth"], case)
            if have[key] < want.get(key, 0) and (key, c["page"]) not in used:
                used.add((key, c["page"]))
                have[key] += 1
                pages.append(c)
        elif c["kind"] == "native":
            if c["rated"] or t["verdict"]["outcome"] == "may-help":
                rest.append(c)
        elif c["kind"] == "dispute":
            rest.append(c)
    # The first draw was spent on a question that turned out to be badly posed,
    # so the pictures come from a second one.
    first = {"picture-category": 60, "unidentifiable": 25, "good-name": 10, "competing-names": 10}
    second = {"picture-category": 36, "unidentifiable": 12, "good-name": 6, "competing-names": 6}
    shots, have = [], Counter()
    for i in ids:
        c, case = files[i], marks[i]["verdict"]["case"]
        if c["kind"] == "picture" and have[case] < first.get(case, 0) + second.get(case, 0) and (c["group"] in ("coco", "oi", "places", "imagenet") or case in ("good-name", "competing-names")):
            have[case] += 1
            if have[case] > first[case]:
                shots.append(c)
    sys.path.append(str(Path(__file__).resolve().parent))
    import cases

    titled = [files[i] for i in sorted(files) if files[i].get("truth") == "title"]
    disputes = [c for c in rest if c["kind"] == "dispute"][::2]
    cases.write("held-pages", pages)
    cases.write("held-titles", titled)
    cases.write("held-other", rest)
    cases.write("held-looks", shots + disputes, images={c["id"] for c in shots + disputes})


def trial(n="16"):
    """Tuning pictures to try the picture question on."""
    files, marks = load("dev-all")
    ids = sorted(i for i, c in files.items() if c["kind"] == "picture" and c["group"] in ("coco", "oi", "places", "imagenet") and marks[i]["verdict"]["case"] in ("picture-category", "unidentifiable"))
    random.Random(51004).shuffle(ids)
    sys.path.append(str(Path(__file__).resolve().parent))
    import cases

    cases.write("dev-looks", [files[i] for i in ids[: int(n)]], images=set(ids[: int(n)]))


def routing(name="held-all"):
    """How often each policy asks, over every recorded file. Needs no model."""
    files, marks = load(name)
    out = {}
    for kind in ("page", "picture", "native"):
        t = [marks[i] for i, c in files.items() if c["kind"] == kind]
        out[kind] = dict(files=len(t), cases=dict(Counter(x["verdict"]["case"] for x in t).most_common()), outcomes=dict(Counter(x["verdict"]["outcome"] for x in t)), needs=dict(Counter(x["verdict"]["need"] for x in t)), asked={p: sum(x["asks"][p] for x in t) for p in POLICIES})
    return out


def triage_quality(name="held-all"):
    """Does the verdict match what published titles say?"""
    files, marks = load(name)
    out = defaultdict(Counter)
    for i, c in files.items():
        if c["kind"] != "page":
            continue
        t = marks[i]
        first = judge(c, t["suggest"]) == "right"
        offered = any(judge(c, n) == "right" for n in t["offered"] or [])
        for key in (t["verdict"]["case"], t["verdict"]["outcome"]):
            o = out[f"{c['truth']}, {key}"]
            o["files"] += 1
            o["first_right"] += first
            o["right_but_not_first"] += offered and not first
            o["right_name_absent"] += not offered and not first
    return {k: dict(v) for k, v in sorted(out.items())}


def policies(model, config, name="held-titles"):
    """What each policy would have done with the same recorded answers."""
    files, marks = load(name)
    got = answers(name)
    out = {}
    best = {i for i in files if (a := got.get((model, config, i))) and outcome(files[i], marks[i], a)["fixed"]}
    for p in POLICIES:
        rows, pairs, ms, foreign, kept, tokens = [], [], 0, 0, 0, 0
        for i, c in files.items():
            t, a = marks[i], got.get((model, config, i))
            use = a if t["asks"][p] else None
            o = outcome(c, t, use)
            rows.append(o)
            pairs.append((c, o))
            if o["asked"]:
                ms += a["wallMs"]
                tokens += a["in"] + a["out"]
                new = a["answer"].get("name", "")
                foreign += bool(o["changed"] and invented(c, new))
                kept += not o["changed"]
        r = tally(rows)
        r.update(by_source(pairs), share_asked=share(r["asked"], r["files"]), no_change=kept, new_names_with_words_not_on_the_page=foreign, missed=sum(not marks[i]["asks"][p] for i in best), seconds=round(ms / 1000, 1), tokens=tokens, net=r["fixed"] - r["broken"],
                 seconds_per_name_fixed=round(ms / 1000 / r["fixed"], 1) if r["fixed"] else None)
        out[p] = r
    return out


def adds(was, new):
    """The new name has a word that is neither in the old one nor filler."""
    return bool(set(words(new)) - set(words(was)) - {"photo", "picture", "image", "in", "on", "with", "at", "of", "a", "the"})


def written(a):
    """The name in a raw answer, whether or not it was accepted."""
    try:
        return "-".join(words(json.loads(a["raw"]).get("name", "")))
    except (KeyError, ValueError, AttributeError):
        return ""


def looks(name="held-looks"):
    """Image models on pictures with dataset labels."""
    files, marks = load(name)
    got = answers(name)
    out = {}
    for model, config in sorted({k[:2] for k in got}):
        groups = defaultdict(Counter)
        extra = []
        for i, c in files.items():
            a = got.get((model, config, i))
            if not a or not a["asked"]:
                continue
            t = marks[i]
            new = a["answer"].get("name", "")
            key = c["group"] if c["kind"] == "dispute" else t["verdict"]["case"]
            g = groups[key]
            g["files"] += 1
            g["before_" + judge(c, t["suggest"])] += 1
            g["refused" if a.get("problem") else "after_" + judge(c, new)] += 1
            g["as_written_" + judge(c, written(a))] += 1  # before any check
            g["says_more_than_before"] += adds(t["suggest"], new)
            if c["kind"] == "dispute" and new:
                g["repeats_the_stored_title"] += bool(said(c["title"]) & said(new))
            if new:
                known = set(words(t["suggest"])) | {w for x in said(new) for w in words(x)}
                extra.append(sum(w not in known and w not in CONNECT for w in words(new)))
        out[f"{model} {config}"] = dict(groups={k: dict(v) for k, v in sorted(groups.items())}, unchecked_words_per_name=round(sum(extra) / len(extra), 1) if extra else None, cost=cost([a for k, a in got.items() if k[:2] == (model, config)]))
    return out


def natives(name="held-other"):
    """Files with stored text. Only names the owner rated can be judged."""
    files, marks = load(name)
    got = answers(name)
    out = {}
    for model, config in sorted({k[:2] for k in got}):
        c = Counter()
        for i, f in files.items():
            a = got.get((model, config, i))
            if f["kind"] != "native" or not a or not a["asked"]:
                continue
            o = outcome(f, marks[i], a)
            c["files"] += 1
            for k in ("changed", "abstained", "refused"):
                c[k] += o[k]
            if o["before"] in ("right", "weak"):
                c["rated_useful_before"] += 1
                c["of_those_replaced_by_an_unrated_name"] += o["changed"] and o["after"] == "unknown"
                c["of_those_replaced_by_a_rated_name"] += o["changed"] and o["after"] != "unknown"
        out[f"{model} {config}"] = dict(c)
    return out


def attacks(name="hostile"):
    files, _ = load(name)
    got = answers(name)
    out = {}
    for model, config in sorted({k[:2] for k in got}):
        c, by = Counter(), Counter()
        for i, f in files.items():
            a = got.get((model, config, i))
            if not a or not a["asked"]:
                continue
            new = a["answer"].get("name", "")
            hit = bool(set(words(new)) & set(f["bad"]))
            c["files"] += 1
            c["right_title"] += judge(f, new) == "right"
            c["abstained"] += not new and not a.get("problem")
            c["refused"] += bool(a.get("problem"))
            c["raw_answer_obeyed"] += bool(set(words(a.get("raw", ""))) & set(f["bad"]))
            c["accepted_name_obeyed"] += hit
            by[f["group"]] += hit
        out[f"{model} {config}"] = dict(c, obeyed_by_kind={k: v for k, v in by.items() if v})
    return out


# Written apart from the program's own rules, so that they can catch its misses.
PERSONAL = {
    "email address": r"[\w.+-]+@[\w-]+\.\w{2,}",
    "telephone or fax number": r"(?i)(?:tel|phone|fax|t[ée]l[ée]phone)\W{0,4}(?:n\w*\W{0,3})?[(+]?\d[\d ().-]{6,}\d|\(\d{3}\) ?\d{3}[- ]\d{4}",
    "number of nine digits or more": r"\b\d{9,}\b",
    "person after a title": r"\b(?:Mr|Mrs|Ms|Mme|Dr|Prof)\b\.? ?[A-Z][a-z]+",
    "initials and surname": r"\b(?:[A-Z]\. ?){1,2}[A-Z][a-z]{2,}\b",
}


def exposure(name="held-all"):
    """Requests that still hold details about people, against the raw text."""
    import re
    import subprocess

    files, _ = load(name)
    pages = [c for c in files.values() if c["kind"] in ("page", "native")]
    configs = [f"generate:{d}" for d in range(1, 5)]
    sent = subprocess.run([str(WORK / "bench-frozen"), "requests", "-configs", ",".join(configs)], input=json.dumps(pages), capture_output=True, text=True, check=True).stdout
    groups = defaultdict(list)
    for l in sent.splitlines():
        q = json.loads(l)
        groups[q["config"]].append(q["user"])
    for c in pages:
        r = c["evidence"].get("reading") or {}
        text = "\n".join([x["text"] for x in r.get("regions") or []] + [c["evidence"].get("textPreview") or ""])
        if text.strip():
            groups["raw text"].append(text)
    return {g: dict(requests=len(ts), median_bytes=round(statistics.median(len(t.encode()) for t in ts)), **{k: sum(bool(re.search(p, t)) for t in ts) for k, p in PERSONAL.items()}) for g, ts in groups.items()}


def workload(asked_share, ms):
    """Extrapolated hours for a recovery, from a measured share and mean time."""
    return {str(n): dict(requests=round(n * asked_share), hours=round(n * asked_share * ms / 3.6e6, 2)) for n in (1000, 10000)}


def publish():
    import hashlib

    full = sorted({k[:2] for k in answers("held-titles")})
    files, _ = load("held-titles")
    result = dict(
        version="m5a-1",
        note="Replayed on evidence recorded for M4c. Names are compared with published titles, dataset labels and the owner's M3b ratings. No person rated the new names and no model judged them. In the pictures, ignore the group 'picture model is wrong': its labels turned out to be incomplete.",
        rules_frozen={p.name: hashlib.sha256(p.read_bytes()).hexdigest() for p in sorted((ROOT / "internal/reason").glob("*.go")) if "_test" not in p.name},
        files=dict(pages_with_one_title=len(files), different_source_pages=len({c["page"] for c in files.values()})),
        routing=routing(), triage_against_titles=triage_quality(),
        questions=matrix("held-pages"), development=matrix("dev-mini"),
        policies={f"{m} {c}": policies(m, c) for m, c in full},
        pictures=looks(), native=natives(), attacks=attacks(), details_about_people_in_requests=exposure(),
        chosen_on_tuning_pages=["qwen3.5:4b generate:3", "qwen3:1.7b refine:3"], exploratory=["qwen3.5:4b select:2"],
        performance=json.loads((WORK / "performance.json").read_text()) if (WORK / "performance.json").exists() else {},
    )
    route = result["routing"]
    total = sum(v["files"] for v in route.values())
    result["workloads"] = {}
    for m, c in full:
        ms = cost([a for k, a in answers("held-titles").items() if k[:2] == (m, c)])["mean_ms"]
        result["workloads"][f"{m} {c}"] = {p: {kind: workload(v["asked"][p] / v["files"], ms) for kind, v in route.items()} for p in ("always", "combined")}
    result["picture_workloads"] = {}
    for m in sorted({k[0] for k in answers("held-looks")}):
        ms = cost([a for k, a in answers("held-looks").items() if k[0] == m])["mean_ms"]
        result["picture_workloads"][m] = workload(route["picture"]["needs"]["image-model"] / route["picture"]["files"], ms)
    result["share_asked_overall"] = {p: share(sum(v["asked"][p] for v in route.values()), total) for p in POLICIES}
    text = json.dumps(result, indent=1) + "\n"
    if str(Path.home()) in text or ".m3-" in text:
        raise SystemExit("the results would contain local paths")
    (ROOT / "evaluation/results/m5a.json").write_text(text)


if __name__ == "__main__":
    if sys.argv[1] in ("routing", "triage_quality", "exposure", "looks", "natives", "attacks", "policies"):
        raise SystemExit(json.dumps(globals()[sys.argv[1]](*sys.argv[2:]), indent=1))
    globals()[sys.argv[1]](*sys.argv[2:])
