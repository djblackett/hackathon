"""Results of M4c, from evidence recorded once and replayed by every method.

    .m3-vision/venv/bin/python -P evaluation/fusion/evaluate.py run       # times the program
    .m3-vision/venv/bin/python -P evaluation/fusion/evaluate.py publish   # evaluation/results/m4c.json

.m3-fusion/runs holds "recovername vision --ocr --always --json" output and the
names that evaluation/fusion/probe made from it. Rules were set on the dev runs
and frozen before the held runs were recorded. Nothing here is a human rating.
"""

import importlib.util
import json
import resource
import subprocess
import sys
import time
from collections import Counter
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from score import matches, supported

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-fusion"
METHODS = ["m3.5", "m4b1", "m4b2", "fallback", "fusion", "routed", "routed:any", "routed:read-first"]
SHORT = {"m3.5": "M3.5 without recognition", "m4b1": "M4b.1 text recognition", "m4b2": "M4b.2 text, then pictures when unnamed", "fallback": "first source that says anything",
         "fusion": "fusion of everything", "routed": "fusion, stop when good enough", "routed:any": "fusion, stop at any name", "routed:read-first": "fusion, text before pictures"}
share = lambda a, b: round(a / b, 3) if b else None


def rows(run):
    return [json.loads(l) for l in open(WORK / "runs" / f"{run}.names.jsonl")]


def titles(run, split):
    """First and offered names against the headings printed on each page."""
    known = {r["path"]: r for r in json.loads((ROOT / ".m3-ocr/manifest.json").read_text()) if r["split"] == split and any(h.strip() for h in r.get("headings") or [])}
    out, groups, pairs, sure = {m: Counter() for m in METHODS}, {}, Counter(), {}
    for j in rows(run):
        r = known.get(j["path"].split(".m3-ocr/")[1])
        if r is None:
            continue
        group = "altered" if "alteration" in r else r["group"]
        text = " ".join([*r["headings"], r.get("text") or " ".join(w["text"] for w in r.get("words") or [])])
        first = {}
        for m in METHODS:
            pool = [n["base"] for n in j["methods"].get(m) or []]
            ok = [any(matches(b, h, r.get("reference", "")) for h in r["headings"]) for b in pool]
            first[m] = bool(ok and ok[0])
            c = out[m]
            c["files"] += 1
            c["first_right"] += first[m]
            c["right_in_three"] += any(ok[:3])
            c["right_in_pool"] += any(ok)
            c["no_name"] += not pool
            c["misleading"] += bool(pool) and supported(pool[0], text) < 0.5
            g = groups.setdefault(group, {}).setdefault(m, Counter())
            g["files"] += 1
            g["first_right"] += first[m]
        for n in (j["methods"]["fusion"] or [])[:1]:
            for key in ("confidence " + n["confidence"], f"level {n.get('level', 0)}"):
                sure.setdefault(key, Counter()).update(files=1, first_right=int(first["fusion"]))
        pairs[("both", "gained", "lost", "neither")[(not first["m4b1"]) * 1 + (not first["fusion"]) * 2]] += 1
    return dict(methods={m: dict(c) for m, c in out.items()}, first_right_by_group={g: {m: [c["first_right"], c["files"]] for m, c in v.items() if m in ("m4b1", "fusion", "routed")} for g, v in groups.items()}, fusion_against_m4b1=dict(pairs), fusion_by_own_judgement={k: dict(sure[k]) for k in sorted(sure)})


def labels():
    """evaluation/vision/evaluate.py, whose name this file shares."""
    sys.path.append(str(ROOT / "evaluation/vision"))
    spec = importlib.util.spec_from_file_location("vision_evaluate", ROOT / "evaluation/vision/evaluate.py")
    if spec.name not in sys.modules:  # detect.py may have loaded it
        sys.modules[spec.name] = m = importlib.util.module_from_spec(spec)
        spec.loader.exec_module(m)
    return sys.modules[spec.name]


def pictures(run):
    """Labels against dataset truth, and which kind of evidence won."""
    E = labels()
    at = {r["path"].split("files/")[-1].replace("/", "__"): i for i, r in enumerate(E.rows)}
    scenes = {"coco", "oi", "places", "imagenet"}
    out = {}
    for j in rows(run):
        i = at.get(Path(j["path"]).name)
        if i is None or E.rows[i]["group"] in ("altered", "strange"):
            continue
        for m in METHODS:
            c = out.setdefault(m, Counter())
            c["pictures"] += 1
            names = j["methods"].get(m) or []
            if not names:
                c["no_name"] += 1
                continue
            n = names[0]
            if n.get("parts"):
                seen = [p["text"] for p in n["parts"] if p["channel"] == "seen"]
                other = [p["text"] for p in n["parts"] if p["channel"] != "seen"]
            elif n["from"].startswith("vision"):
                seen, other = [n["base"].replace("-", " ")], []
            else:
                seen, other = [], [n["base"]]
            ids = [c2 for s in seen for c2 in concepts(E, s, i)]
            c["label_" + E.verdict(ids, i, E.JUDGED) if ids else "words_only"] += 1
            c["label_and_words"] += bool(ids and other)
            c["words_only_on_a_photo"] += bool(not ids and E.rows[i]["group"] in scenes)
            c["descriptive_or_better"] += n.get("level", 2 if n["class"] == "informative" else 1) >= 2
    return {m: dict(c, right_when_judged=share(c["label_right"], c["label_right"] + c["label_wrong"])) for m, c in out.items()}


def concepts(E, text, i):
    ids = []
    while text:
        best = max((x for x in E.BY_NAME if text == x or text.startswith(x + " ")), key=len, default=None)
        if best is None:
            return ids
        ids.append(max(E.BY_NAME[best], key=lambda c: abs(E.JUDGED[i, E.AT[c]])))
        text = text[len(best) :].strip()
    return ids


def levels(run, where=""):
    """What each goal suggests, and how sure it says it is."""
    out = {}
    for j in rows(run):
        if where not in j["path"]:
            continue
        for m in ("fusion", "fusion:descriptive", "fusion:specific"):
            c = out.setdefault(m, Counter())
            c["files"] += 1
            if not j["actions"][m]:
                c["abstained"] += 1
                continue
            n = j["methods"][m][0]
            c[f"level_{n.get('level', 0)}"] += 1
            c["confidence_" + n["confidence"]] += 1
        for m in ("m3.5", "m4b1", "m4b2", "fallback"):
            c = out.setdefault(m, Counter())
            names = j["methods"][m] or []
            c["files"] += 1
            c["no_name" if not names else "informative" if names[0]["class"] == "informative" else "generic"] += 1
    return {m: dict(c) for m, c in out.items()}


def cost(run):
    """Recognition each stopping rule asks for. Times were measured together
    with thirteen other workers, so only their ratio means much."""
    out = {}
    for j in rows(run):
        for policy, steps in [*j["steps"].items(), ("everything", [s for s in ("look", "read") if s in j["millis"]])]:
            c = out.setdefault(policy, Counter())
            c["files"] += 1
            for s in steps:
                c[s] += 1
                c["read_ms"] += j["millis"].get(s, 0) if s == "read" else 0
    return {p: dict(c) for p, c in out.items()}


def changed(run, a="m4b2", b="fusion"):
    """Native files keep their names, and with them any earlier rating."""
    c = Counter()
    for j in rows(run):
        x, y = [(j["methods"].get(m) or [dict(base="")])[0]["base"] for m in (a, b)]
        c["files"] += 1
        c["named_before"] += bool(x)
        c["first_name_changed"] += x != y
    return dict(c)


def fixtures():
    cases = {c["file"]: c for c in json.loads((WORK / "files/made/cases.json").read_text())}
    out = {}
    for j in rows("dev/made"):
        c = cases[Path(j["path"]).name]
        for m in METHODS[:6]:
            names = j["methods"].get(m) or []
            said = names[0]["base"].lower().split("-") if names else []
            has = lambda w: all(p in said for p in w.lower().split("-"))
            if c["doubt"]:  # right means silent, or marked as doubtful
                ok = not names or names[0].get("confidence") == "low"
            else:
                ok = bool(names) and all(any(map(has, g)) for g in c["want"]) and sum(map(has, c["avoid"])) < 2
            t = out.setdefault(c["kind"], {}).setdefault(m, [0, 0])
            t[0] += ok
            t[1] += 1
    return out


GPU = ["--vision", "--vision-dir", ".m3-vision/install-gpu", "--device", "cuda", "--batch", "32"]
CPU = ["--vision", "--vision-dir", ".m3-vision/install", "--device", "cpu"]
RUNS = {"stop when good enough, GPU": ["--ocr", *GPU], "everything, GPU": ["--ocr", "--always", *GPU], "stop when good enough, CPU": ["--ocr", *CPU],
        "pictures only, GPU": GPU, "text only": ["--ocr"], "neither": []}


def run():
    """The program itself on 160 mixed held-out files, one rule after another."""
    files = [str(p) for g in ("coco", "oi", "places", "app", "chart", "rvl") for p in sorted((WORK / "files/held").glob(g + "__*"))[:20]] + (WORK / "held.list").read_text().split("\n")[:-1][::17][:40]
    out = {}
    for name, args in RUNS.items():
        was, start = resource.getrusage(resource.RUSAGE_CHILDREN), time.perf_counter()
        raw = subprocess.run([WORK / "bin/recovername", "suggest", "--json", "--workers", "6", *args, *files], check=True, capture_output=True, cwd=ROOT).stdout
        took, now = time.perf_counter() - start, resource.getrusage(resource.RUSAGE_CHILDREN)
        r = json.loads(raw)
        ms = sorted(f["millis"] for f in r["files"])
        used = now.ru_utime + now.ru_stime - was.ru_utime - was.ru_stime
        out[name] = dict(files=len(ms), seconds=round(took, 1), files_per_second=round(len(ms) / took, 1), processor_seconds=round(used, 1), ran=r["ran"], batches=r.get("batches", 0), device=r.get("device", ""),
                         median_ms=ms[len(ms) // 2], p95_ms=ms[len(ms) * 95 // 100], levels=dict(Counter(f["name"]["levelName"] for f in r["files"])), unresolved=dict(Counter(f["unresolved"]["gap"] for f in r["files"] if f.get("unresolved"))))
        print(name, out[name])
    (WORK / "timing.json").write_text(json.dumps(out))


def publish():
    import detect

    result = dict(
        version="m4c-1", methods=SHORT,
        note="Automated comparison with published labels. No name was rated by a person. Fixtures were used while building; held-out sets were scored after the rules were frozen.",
        titles=dict(tune=titles("dev/ocr", "tune"), held=titles("held/ocr", "held")),
        pictures=dict(tune=pictures("dev/vis"), held=pictures("held/vis")),
        coverage={"40 WebP": levels("dev/cov", "webp-m3a"), "300 web pictures": levels("dev/cov", "/web/"), "32 PDFs": levels("dev/cov", "pdf"), "250 extensionless": levels("dev/m3a")},
        native_names=changed("dev/m3a"), fixtures=fixtures(), recognition_asked_for=dict(titles=cost("held/ocr"), pictures=cost("held/vis"), web=cost("dev/cov")),
        performance=json.loads((WORK / "timing.json").read_text()), detector=detect.results(),
    )
    text = json.dumps(result, indent=1, sort_keys=False) + "\n"
    if str(Path.home()) in text or "files/" in text:
        raise SystemExit("the results would contain local paths")
    (ROOT / "evaluation/results/m4c.json").write_text(text)


if __name__ == "__main__":
    {"run": run, "publish": publish}[sys.argv[1]]()
