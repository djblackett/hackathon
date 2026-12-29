"""Measures what `combine` adds to names, against known truth.

    python3 -P evaluation/combine/measure.py documents dev|held [program]
    python3 -P evaluation/combine/measure.py pictures dev|held [program]
    python3 -P evaluation/combine/measure.py transfer [program]    # reports of M6b to M6c.3, made-up names
    python3 -P evaluation/combine/measure.py copies [program]      # work that copies spare
    python3 -P evaluation/combine/measure.py scale [program]       # large reports

Five ways to name are compared: every file alone (M5c), taking over the file
name of any related file, verified relations only, all relations without
weighing conflicts, and the complete rules. Families are independent, files of
one family are not, so rates are given by family too. Only counts are printed.
"""

import json
import os
import re
import subprocess
import sys
import time
from collections import Counter, defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path += [str(ROOT / "evaluation/combine"), str(ROOT / "evaluation/relate")]
import texts as T  # noqa: E402

WORK = ROOT / ".m3-combine"
ENV = dict(os.environ, PATH=f"{ROOT}/.m3-ocr/shim:" + os.environ["PATH"], TESSDATA_PREFIX=f"{ROOT}/.m3-ocr/tessdata")
MARK = re.compile(r"-possible-(cut-off-copy|damaged-copy|copy|fragment|version|pages|part|picture|crop)$")
SMALL = set("a an and as at by for from in into is it its of on or that the this to with within".split())
WAYS = ["alone", "file names", "verified", "unweighed", "complete"]


def terms(name):
    return [w for w in re.findall(r"[a-z0-9]+", name.lower()) if w not in SMALL]


def run(program, *args, cwd=WORK, **env):
    begin = time.time()
    p = subprocess.run(["/usr/bin/time", "-f", "%M", program, *map(str, args)], cwd=cwd, capture_output=True, text=True, env=ENV | env)
    if p.returncode not in (0, 3):
        sys.exit(p.stderr)
    return dict(seconds=round(time.time() - begin, 2), peak_mb=round(int(p.stderr.strip().split("\n")[-1]) / 1024))


def workflow(program, half, folder, analyze=(), relate=()):
    """The three commands as a user runs them."""
    out = {k: WORK / f"{half}-{k}.json" for k in ("names", "relations", "combined", "verified")}
    for p in out.values():
        p.unlink(missing_ok=True)
    cost = dict(analyze=run(program, "analyze", "--quiet", "--workers", 12, *analyze, "--report", out["names"], folder))
    cost["relate"] = run(program, "relate", "--quiet", "--workers", 12, "--from", out["names"], *relate, "--report", out["relations"])
    cost["combine"] = run(program, "combine", "--quiet", "--from", out["names"], "--relations", out["relations"], "--report", out["combined"])
    run(program, "combine", "--quiet", "--verified-only", "--from", out["names"], "--relations", out["relations"], "--report", out["verified"])
    cost["report_bytes"] = {k: p.stat().st_size for k, p in out.items()}
    return {k: json.loads(p.read_text()) for k, p in out.items()}, cost


def neighbours(relations):
    """All files that any relation or group connects with a file."""
    near = defaultdict(list)
    groups = [g["files"] for k in ("copies", "texts", "passages", "templates", "families", "sharedIds", "pictures") for g in relations.get(k) or []]
    groups += [[r["from"], r["to"]] for r in relations.get("relations") or [] if r.get("to")]
    for g in groups:
        for a in g:
            near[a] += [b for b in g if b != a]
    return near


def ways(reports, stem):
    """For each way and file: what is offered first, and whether it is only an
    alternative. A file's own name is never replaced, except by the naive way."""
    own = {f["id"]: f["proposal"] for f in reports["names"]["files"]}
    path = {f["id"]: f["path"] for f in reports["names"]["files"]}
    out = {w: {} for w in WAYS}
    near = neighbours(reports["relations"])
    for i, p in own.items():
        out["alone"][i] = dict(name=p.get("name"), how="own")
        known = [stem(path[n]) for n in near[i]]
        known = [s for s in known if len([w for w in terms(s) if not w.isdigit()]) >= 2]
        out["file names"][i] = dict(name=known[0], how="proposed") if known else out["alone"][i]
    for way, key in (("verified", "verified"), ("unweighed", "combined"), ("complete", "combined")):
        by = {f["id"]: f for f in reports[key]["files"]}
        for i, p in own.items():
            best = out["alone"][i]
            for b in by.get(i, {}).get("borrowed", []):
                offered = b["use"] != "rejected"
                if way == "unweighed":
                    offered |= bool(b.get("conflicts"))
                if offered:
                    x = dict(name=b["name"], how=b["use"], verified=b["verified"], relation=b.get("reading") or b["relation"], source=b["source"], split=any("another counterpart" in c for c in b.get("conflicts", [])), base=MARK.sub("", b["name"]))
                    if way == "unweighed":
                        x |= dict(how="proposed", split=False)
                    # A proposal comes first where the file has none or a general
                    # one; an alternative only where it has none.
                    if x["how"] == "proposed" or not best["name"]:
                        best = x
                    break
            out[way][i] = best
    return out


def share(n, of):
    return dict(n=n, of=of, share=round(n / of, 4) if of else None)


def bound(wrong, n):
    return dict(wrong=wrong, of=n, share=round(wrong / n, 4) if n else None, upper_95=T.upper(wrong, n) if n else None)


def compare(reports, truth, judge, stem):
    """truth gives a file's record by id; judge says right, partly, wrong or
    none of a name."""
    chosen = ways(reports, stem)
    out = {}
    for way in WAYS:
        c, fam, by = Counter(), defaultdict(Counter), defaultdict(Counter)
        for i, x in chosen[way].items():
            t, v = truth[i], judge(truth[i := i], x.get("base") or x["name"])
            before = judge(t, chosen["alone"][i]["name"])
            c[v] += 1
            changed = x["how"] != "own"
            if changed:
                c["changed"] += 1
                c["gained a name"] += before == "none"
                c["gained the right name"] += before == "none" and v == "right"
                c["gained a wrong name"] += before == "none" and v == "wrong"
                c["right name lost"] += before == "right" and v != "right"
                c["wrong name mended"] += before == "wrong" and v == "right"
                c["only an alternative"] += x["how"] == "alternative"
                c["several shown, none chosen"] += x.get("split", False)
                fam[t["family"]][v] += 1
                if "relation" in x:
                    by[x["relation"]][v] += 1
                    s = truth.get(x["source"])
                    if s and str(s["family"]) != str(t["family"]):
                        by[x["relation"]]["from another family"] += 1
                        c["from another family"] += 1
        out[way] = dict(files=len(chosen[way]), **c, families_changed=len(fam), families_with_a_wrong_name=bound(sum(f["wrong"] > 0 for f in fam.values()), len(fam)), by_relation={k: dict(v) for k, v in sorted(by.items())})
    return out


# ---- documents


def document_judge(t, name):
    """right: most of the name is the title, and the name says enough of it.
    partly: the document says all of it, but it is not the title."""
    if not name:
        return "none"
    n, title, body = terms(name), set(terms(t["title"])), set(t["words"])
    hit = [w for w in n if w in title]
    if len(set(hit)) >= min(2, len(title)) and len(hit) >= .6 * len(n):
        return "right"
    if len(name) >= 40:  # long names end anywhere, also inside a word
        n = n[:-1]
    return "partly" if all(w in body or w in title for w in n) else "wrong"


def documents(program, half):
    import documents as D
    folder, files = D.build(half)
    truth = {f["path"]: f for f in files}
    reports, cost = workflow(program, half, half, ["--reuse-copies"], ["--versions", "--stated", "--references", "--damaged"])
    by_id = {f["id"]: truth[os.path.relpath(f["path"], half)] for f in reports["names"]["files"]}
    out = dict(files=len(files), families=len({str(f["family"]).split(".")[0] for f in files}), cost=cost)
    out["ways"] = compare(reports, by_id, document_judge, lambda p: Path(p).stem)

    # What the uncertain part offers, whether or not it would come first.
    offers, apart, kinds = defaultdict(Counter), Counter(), defaultdict(Counter)
    for f in reports["combined"]["files"]:
        t = by_id[f["id"]]
        kinds[f"{t['case']}: {t['role']}"][f["decision"]] += 1
        for b in f.get("borrowed", []):
            s = by_id[b["source"]]
            v = document_judge(t, MARK.sub("", b["name"]))
            where = offers[f"{b.get('reading') or b['relation']}, {'verified' if b['verified'] else 'uncertain'}, {b['use']}"]
            where[v] += 1
            where["another family"] += str(s["family"]) != str(t["family"])
            if b["use"] != "rejected":
                numbers = [w for w in terms(MARK.sub("", b["name"])) if w.isdigit() and w not in t["words"]]
                where["a number the file does not have"] += bool(numbers)
                m = MARK.search(b["name"])
                if m:
                    honest = {"cut-off-copy": ("cut",), "damaged-copy": ("damaged", "cut", "fragment"), "fragment": ("fragment", "cut", "damaged"), "version": ("version", "earlier", "whole", "other format")}.get(m[1])
                    where["marked as it is" if honest is None or t["role"] in honest else "marked as what it is not"] += 1
        if f.get("apart"):
            said = re.search(r"\d+", f["apart"]["adds"])
            apart["right" if t["version"] and said and int(said[0]) == t["version"] else "wrong"] += 1
    out["offers"] = {k: dict(v) for k, v in sorted(offers.items())}
    out["told apart by their own version"] = dict(apart)
    out["decisions"] = {k: dict(v) for k, v in sorted(kinds.items())}
    g = reports["combined"]["summary"]
    out["summary"] = g
    own = defaultdict(Counter)
    for f in reports["names"]["files"]:
        p = f["proposal"]
        if p.get("name"):
            own[f"{p.get('confidence')}, {'disputed' if p.get('conflicts') else 'undisputed'}"][document_judge(by_id[f["id"]], p["name"])] += 1
    out["own names by confidence"] = {k: dict(v) for k, v in own.items()}
    return out


# ---- pictures


def pictures(program, half):
    sys.path.append(str(ROOT / "evaluation/policy"))
    import verdicts as V
    about = WORK / f"pictures-{half}.json"
    if not about.exists():
        subprocess.run([ROOT / ".m3-vision/venv/bin/python", "-P", ROOT / "evaluation/combine/photos.py", half], check=True, stdout=sys.stderr)
    files = json.loads(about.read_text())
    truths = {c["id"]: V.look.Truth(c) for c in json.loads((ROOT / f".m3-vlm/cases/{half}.json").read_text())}
    folder, elsewhere = f"pictures-{half}", f"pictures-{half}-elsewhere"
    truth = {f"{elsewhere if f['apart'] else folder}/{f['path']}": f for f in files}
    judge = lambda t, name: truths[t["id"]].judge(name) if name else "none"
    labels = ["--vision-dir", ROOT / ".m3-vision/install"]
    reports, cost = workflow(program, folder, folder, ["--reuse-copies", *labels], ["--crops"])
    by_id = {f["id"]: truth[f["path"]] for f in reports["names"]["files"]}
    out = dict(files=len(by_id), families=len({t["family"] for t in by_id.values()}), cost=cost)
    out["ways"] = compare(reports, by_id, judge, lambda p: Path(p).stem)
    offers, roles = defaultdict(Counter), defaultdict(Counter)
    for f in reports["combined"]["files"]:
        t = by_id[f["id"]]
        roles[t["role"]][f["decision"]] += 1
        for b in f.get("borrowed", []):
            base = MARK.sub("", b["name"])
            where = offers[f"{b.get('reading') or b['relation']}, {'verified' if b['verified'] else 'uncertain'}, {b['use']}"]
            where[judge(t, base)] += 1
            where["another family"] += by_id[b["source"]]["family"] != t["family"]
            if b["use"] != "rejected" and "crop" in t["role"]:
                offers["of these, for a " + t["role"]][judge(t, base)] += 1
    out["offers"], out["decisions"] = ({k: dict(v) for k, v in sorted(x.items())} for x in (offers, roles))
    out["summary"] = reports["combined"]["summary"]

    # Copies that another run analysed without a picture model.
    for name in ("other-names", "both"):
        (WORK / f"{folder}-{name}.json").unlink(missing_ok=True)
    run(program, "analyze", "--quiet", "--workers", 12, "--vision-dir", WORK / "none", "--report", WORK / f"{folder}-other-names.json", elsewhere)
    c = run(program, "combine", "--quiet", "--from", WORK / f"{folder}-names.json", "--from", WORK / f"{folder}-other-names.json", "--report", WORK / f"{folder}-both.json")
    both = {f["id"]: f for f in json.loads((WORK / f"{folder}-both.json").read_text())["files"]}
    n = Counter()
    for f in json.loads((WORK / f"{folder}-other-names.json").read_text())["files"]:
        t, x = truth[f["path"]], both.get(f["id"], {})
        n["alone: " + judge(t, f["proposal"].get("name"))] += 1
        got = [b for b in x.get("borrowed", []) if b["use"] == "proposed"]
        n["with the other analysis: " + judge(t, got[0]["name"] if got else f["proposal"].get("name"))] += 1
    out["copies that another run analysed without a picture model"] = dict(n) | dict(cost=c)
    return out


# ---- transfer between families, with made-up names


def invented(n):
    """Two words that belong to one family only."""
    a = "bcdfghjklmnpqrstvwxz"
    f = lambda k: "".join(a[k // 20 ** i % 20] + "aeiou"[(k >> i) % 5] for i in range(4))
    return f"{f(n)} {f(n * 7 + 3)}"


def transfer(program, half="dev"):
    """Names half of the files after their family and counts what crosses to
    another family. The relations are the real ones of the earlier milestones,
    so this measures the choice of relations and not the names."""
    import random
    import linked as L
    out = {}
    P = ROOT / ".m3-pictures"
    # Pictures from the web occur under several addresses. M6c.3 looked at the
    # pairs that it found and noted which show one picture.
    known_pairs = json.loads((P / f"{half}-known.json").read_text())
    parent = {}

    def root(x):
        while parent.setdefault(x, x) != x:
            x = parent[x]
        return x
    for k, v in known_pairs.items():
        if v == "copy":
            a, b = k.split("|")
            parent[root(a)] = root(b)
    pictures = {f["path"]: (root(f["source"]), f["series"], f["source"] if f["kind"] == "web" else "") for f in json.loads((P / f"{half}.json").read_text())}
    folder, truth = L.corpus(half)
    whole = WORK / f"transfer-{half}-linked.json"
    if not whole.exists():
        run(program, "relate", "--quiet", "--workers", 12, "--versions", "--stated", "--references", "--damaged", "--report", whole, ".", cwd=folder)
    documents = {p: (str(f["group"]), str(f["group"]).strip("[]").split(",")[0]) for p, f in truth["files"].items()}
    for name, report, family, basis in (("pictures", P / f"{half}-report.json", pictures, "labels"), ("documents", whole, documents, "file")):
        r = json.loads(report.read_text())
        rng, number, files = random.Random(1), {}, []
        key = lambda p: next((k for k in (os.path.normpath(p), os.path.normpath(p).split("/", 1)[-1], Path(p).name) if k in family), None)
        known = {}
        for f in r["files"]:
            k = key(f["path"])
            if k is None:
                continue
            known[f["id"]] = family[k]
            text = invented(number.setdefault(family[k][0], len(number)))
            p = dict(level="unidentified", review="none", shares=0)
            if rng.random() < .5:
                support = f'title: "{text}", ' + ("written in the file" if basis == "file" else "recognised by the small picture model")
                p = dict(name=text.replace(" ", "-"), level="descriptive", basis=basis, confidence="medium" if basis == "labels" else "high", review="check", support=[support], shares=1)
            files.append(dict(id=f["id"], path=f["path"], bytes=f.get("bytes", 0), sha256=T.digest(f["id"]), finding="named", proposal=p, stages=[]))
        made, result = WORK / f"transfer-{half}-{name}-names.json", WORK / f"transfer-{half}-{name}.json"
        made.write_text(json.dumps(dict(schema="analysis-1", complete=True, files=files)))
        result.unlink(missing_ok=True)
        cost = run(program, "combine", "--quiet", "--verify", "none", "--from", made, "--relations", report, "--report", result)
        c = json.loads(result.read_text())
        by, wrong, fams = defaultdict(Counter), defaultdict(set), defaultdict(set)
        for f in c["files"]:
            t = known[f["id"]]
            for b in f.get("borrowed", []):
                s = known[b["source"]]
                k = f"{b.get('reading') or b['relation']}, {'verified' if b['verified'] else 'uncertain'}, {'offered' if b['use'] != 'rejected' else 'rejected'}"
                same = s[0] == t[0]
                if not same and len(s) > 2 and s[2] and t[2] and "|".join(sorted((s[2], t[2]))) not in known_pairs:
                    by[k]["nobody looked"] += 1
                    continue
                by[k]["same source" if same else "other member of its series" if s[1] == t[1] else "unrelated"] += 1
                fams[k].add(t[0])
                if not same:
                    wrong[k].add(t[0])
        unnamed = {f["id"] for f in files if "name" not in f["proposal"]}
        out[name] = dict(files=len(files), families=len(number), unnamed=len(unnamed), unnamed_with_an_offer=sum(f["id"] in unnamed and any(b["use"] != "rejected" for b in f.get("borrowed", [])) for f in c["files"]),
                         decisions=c["summary"]["relations"]["decisions"], cost=cost, by_relation={k: dict(v) | dict(families=bound(len(wrong[k]), len(fams[k]))) for k, v in sorted(by.items())}, refused=c["summary"]["relations"]["refused"])
    return out


# ---- work that copies spare


def copies(program):
    """The same number of files with a growing share of exact copies."""
    import random
    import shutil
    folder = WORK / "dev"
    pool = [p for p in sorted(folder.rglob("*")) if p.is_file() and "copy" not in p.name]
    pool += [p for p in sorted((WORK / "pictures-dev").rglob("*")) if p.is_file() and p.stat().st_size > 30_000]
    rng, out, total = random.Random(5), {}, 240
    seen, unique = set(), []
    for p in rng.sample(pool, len(pool)):
        h = T.hashlib.sha256(p.read_bytes()).digest()
        if h not in seen:
            seen.add(h)
            unique.append(p)
    where = WORK / "copies"
    for part in (0, .25, .5, .75, .9):
        if where.exists():
            shutil.rmtree(where)  # made here
        where.mkdir()
        base = unique[:round(total * (1 - part))]
        for i in range(total):
            p = base[i % len(base)]
            shutil.copyfile(p, where / f"{i:04d}{p.suffix}")
        seconds, names = defaultdict(list), {}
        for turn in range(3):
            for way in ([], ["--reuse-copies"])[::1 if turn % 2 else -1]:
                report = WORK / "copies.json"
                report.unlink(missing_ok=True)
                seconds[bool(way)].append(run(program, "analyze", "--quiet", "--workers", 4, *way, "--report", report, where)["seconds"])
                r = json.loads(report.read_text())
                names[bool(way)] = [(f["path"], f["proposal"], f.get("sameAs")) for f in r["files"]]
                if way:
                    opened = sum(s["did"] != "reused" for f in r["files"] for s in f["stages"] if s["stage"] == "open")
        a, b = (sorted(seconds[k])[1] for k in (False, True))
        out[f"{part:.0%} copies"] = dict(files=total, seconds=a, seconds_with_reuse=b, saved=round(1 - b / a, 3), opened_with_reuse=opened, same_names=names[False] == names[True], all_seconds=dict(plain=seconds[False], reuse=seconds[True]))
    shutil.rmtree(where)
    return out


# ---- large reports


def scale(program):
    """Reports as analyze and relate write them, about files that do not exist."""
    possible = lambda what: dict(what=what, strength="possible", because=["made up"])
    shapes = {
        "unrelated": lambda n, ids: {},
        "pairs of equal texts": lambda n, ids: dict(texts=[dict(id=f"text-{i}", same="characters", files=ids[i:i + 2], words=300, formats=["pdf", "txt"], strength="proven", evidence={}) for i in range(0, n - 1, 2)]),
        "one group of equal texts": lambda n, ids: dict(texts=[dict(id="text-1", same="characters", files=ids, words=300, formats=["pdf"], strength="proven", evidence={})]),
        "one family of versions": lambda n, ids: dict(families=[dict(id="versions-1", files=ids, order="none", ordered=0, pairs=0, reading=possible("versions"))]),
        "one form": lambda n, ids: dict(templates=[dict(id="form-1", files=ids, reading=possible("same-template"))]),
        "looks in tens": lambda n, ids: dict(pictures=[dict(id=f"looks-{i}", same="look", files=ids[i:i + 10], strength="possible", evidence={}, reading=possible("saved-again")) for i in range(0, n, 10)]),
        "all cut from one file": lambda n, ids: dict(relations=[{"from": i, "to": ids[0], "type": "prefix-of", "strength": "proven", "evidence": [], "reading": possible("cut-off")} for i in ids[1:]]),
        "ambiguous": lambda n, ids: dict(relations=[{"from": i, "type": "prefix-of", "strength": "insufficient", "fits": 9, "candidates": ids[:5], "evidence": []} for i in ids]),
    }
    versions = json.loads((WORK / "dev-relations.json").read_text())["versions"]
    out = {}
    for n in (10_000, 50_000):
        for shape, make in [("equal bytes, groups of 20", None), *shapes.items()]:
            ids = [f"{i:016x}" for i in range(n)]
            files = []
            for i, x in enumerate(ids):
                text = invented(i)
                named = i % 3 == 0
                p = dict(name=text.replace(" ", "-"), level="descriptive", basis="file", confidence="high", review="check", support=[f'title: "{text}", written in the file'], shares=1) if named else dict(level="unidentified", review="none", shares=0)
                files.append(dict(id=x, path=f"/none/{i:06d}.pdf", bytes=1000, sha256=T.digest(str(i // 20 if make is None else i)), finding="named", proposal=p, stages=[]))
            a, b, c = (WORK / f"scale-{k}.json" for k in ("names", "relations", "combined"))
            a.write_text(json.dumps(dict(schema="analysis-1", complete=True, files=files)))
            b.write_text(json.dumps(dict(schema="relations-1", complete=True, versions=versions, files=[dict(id=f["id"], path=f["path"], bytes=1000) for f in files]) | (make(n, ids) if make else {})))
            seen, best = set(), None
            for _ in range(2):
                c.unlink(missing_ok=True)
                cost = run(program, "combine", "--quiet", "--verify", "none", "--from", a, "--relations", b, "--report", c)
                r = json.loads(c.read_text())
                r.pop("millis")
                seen.add(T.digest(json.dumps(r)))
                best = min(best or cost, cost, key=lambda x: x["seconds"])
            out[f"{shape}, {n}"] = best | dict(report_mb=round(c.stat().st_size / 1e6, 1), input_mb=round((a.stat().st_size + b.stat().st_size) / 1e6, 1), listed=len(r["files"]), same_twice=len(seen) == 1)
    for p in WORK.glob("scale-*.json"):
        p.unlink()  # made here
    return out


def main():
    what, *rest = sys.argv[1:]
    half = [a for a in rest if a in ("dev", "held")]
    program = str(Path(([a for a in rest if a not in half] or [ROOT / ".m3-combine/rn"])[0]).resolve())
    WORK.mkdir(exist_ok=True)
    result = globals()[what](program, *half)
    (WORK / f"result-{'-'.join([what, *half])}.json").write_text(json.dumps(result, indent=1) + "\n")
    print(json.dumps(result, indent=1))


if __name__ == "__main__":
    main()
