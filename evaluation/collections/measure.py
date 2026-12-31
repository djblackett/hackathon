"""Measures `collections` against known truth.

    python3 -P evaluation/collections/measure.py groups dev|held [program]
    python3 -P evaluation/collections/measure.py scale [program]

The folders come from corpus.py. A collection is right only if every member is:
one stranger among fifty makes it wrong. Copies count as one content. Rates are
given with the upper end of a 95 % interval over collections. With --names, the
wrong collections and all titles are printed for a look; only counts are kept.
"""

import hashlib
import json
import os
import subprocess
import sys
import time
from collections import Counter, defaultdict
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
sys.path.insert(0, str(ROOT / "evaluation/relate"))
from texts import upper  # noqa: E402

WORK = ROOT / ".m3-collect"
ENV = dict(os.environ, PATH=f"{ROOT}/.m3-ocr/shim:" + os.environ["PATH"], TESSDATA_PREFIX=f"{ROOT}/.m3-ocr/tessdata")
SAME_LINE = ("versions", "renditions", "damaged", "damaged-siblings", "pictures", "equal-text", "equal-pictures")


def digest(b):
    return hashlib.sha256(b if isinstance(b, bytes) else b.encode()).hexdigest()


def run(program, *args, ok=(0, 3)):
    begin = time.time()
    p = subprocess.run(["/usr/bin/time", "-f", "%M", program, *map(str, args)], cwd=WORK, capture_output=True, text=True, env=ENV)
    if p.returncode not in ok:
        sys.exit(p.stderr[-2000:])
    return dict(seconds=round(time.time() - begin, 2), peak_mb=round(int(p.stderr.strip().split("\n")[-1]) / 1024), exit=p.returncode), p.stdout


def components(pairs):
    up = {}

    def top(x):
        up.setdefault(x, x)
        while up[x] != x:
            up[x] = up[up[x]]
            x = up[x]
        return x
    for a, b in pairs:
        up[top(a)] = top(b)
    out = defaultdict(set)
    for x in list(up):
        out[top(x)].add(x)
    return list(out.values())


def groups(program, half, show):
    truth = json.loads((WORK / f"{half}-truth.json").read_text())
    review = WORK / f"{half}-review"
    for f in review.glob("*") if review.exists() else ():
        f.unlink()  # made here
    before = {p.name: digest(p.read_bytes()) + str(p.stat().st_mtime_ns) for p in (WORK / half).iterdir()}
    cost = dict(scan=run(program, "collections", "scan", "--dir", review, "--quiet", "--workers", 12, "--transactions", WORK / half)[0])
    r = json.loads((review / "collections.json").read_text())
    first = (review / "collections.json").read_bytes()
    cost["build"] = run(program, "collections", "build", "--dir", review, "--quiet", "--transactions")[0]
    out = dict(files=r["summary"]["files"], contents=r["summary"]["contents"], cost=cost, same_twice=first == (review / "collections.json").read_bytes(), complete=r["complete"], incomplete=r.get("incomplete"))
    path = {f["id"]: Path(f["path"]).name for f in r["files"]}
    sha = {f["id"]: f["sha256"] for f in r["files"]}
    # Equal bytes can come from several projects, such as one licence text.
    lines, projects, deals, named = defaultdict(set), defaultdict(set), defaultdict(set), {}
    for t in truth.values():
        lines[t["sha"]].add(t["line"])
        projects[t["sha"]].add(t["project"])
        if t.get("deal"):
            deals[t["sha"]].add(t["deal"])
        if t.get("names"):  # a statement of account, which belongs to none of the deals
            named[t["sha"]] = t["names"]

    kinds = defaultdict(Counter)
    spread = defaultdict(lambda: defaultdict(set))
    covered = defaultdict(set)
    for c in r["collections"]:
        k = kinds[c["kind"]]
        ids = [m["file"] for m in c["members"]]
        by = deals if c["kind"] == "transaction" else lines
        if c["kind"] in SAME_LINE + ("transaction",):
            tally = Counter(x for i in ids for x in by[sha[i]])
            main = tally.most_common(1)[0][0] if tally else None
            wrong = [i for i in ids if main not in by[sha[i]]]
            spread[c["kind"]][main].add(c["id"])
            covered[c["kind"]] |= {(main, sha[i]) for i in ids if i not in wrong}
        elif c["kind"] == "references":  # strangers' papers with one number
            wrong = [i for i in ids if "papers" in projects[sha[i]] and deals[sha[i]] != deals[sha[ids[0]]] and not any(d in named.get(sha[i], "") for d in deals[sha[ids[0]]])]
        else:
            wrong = []  # equal bytes, which the program compared
        wrong_files = len(wrong)
        k["collections"] += 1
        k["members"] += len(ids)
        k["wrong members"] += wrong_files
        k["collections with a wrong member"] += bool(wrong)
        k["with a title"] += not c.get("neutral")
        k["over two projects"] += not set.intersection(*(projects[sha[i]] for i in ids))
        k["with undecided members"] += any(m.get("undecided") for m in c["members"])
        # Would a reviewer be told to look? Every uncertain one is for review.
        k["wrong ones marked for a closer look"] += bool(wrong) and bool(c.get("review") or any(m.get("against") for m in c["members"]))
        if show and wrong:
            print("WRONG", c["id"], c["kind"], [(truth[path[i]]["line"], truth[path[i]].get("deal"), i in wrong) for i in ids][:8])
        if show and not c.get("neutral"):
            print("TITLE", c["kind"], c["name"], "|", truth[path[ids[0]]]["project"], truth[path[ids[0]]]["name"])
    for kind, k in kinds.items():
        k["wrong at most, by collection"] = upper(k["collections with a wrong member"], k["collections"])
        k["lines over several collections"] = sum(len(v) > 1 for v in spread[kind].values())

    # What should have been found.
    known = {t["sha"] for t in truth.values()} & set(sha.values())
    want = defaultdict(set)
    pictures = {t["line"] for t in truth.values() if t["name"].lower().endswith((".png", ".jpg", ".jpeg", ".gif"))}
    for t in truth.values():
        if t["sha"] in known and t["project"] != "papers":
            want[t["line"]].add((t["release"], t["sha"], t.get("made")))
    expected = {"versions": defaultdict(set), "damaged": defaultdict(set), "pictures": defaultdict(set), "transaction": defaultdict(set)}
    for line, all_ in want.items():
        shown = line in pictures
        plain = {s for v, s, made in all_ if made in (None, "copy")}
        if len(plain) > 1:
            expected["pictures" if shown else "versions"][line] |= plain
        for v, s, made in all_:
            if made == "cut":
                expected["damaged"][line].add(s)
            if made in ("resized", "cropped"):
                expected["pictures"][line].add(s)
    for t in truth.values():
        if t.get("deal"):
            expected["transaction"][t["deal"]].add(t["sha"])
    anywhere = {s for v in covered.values() for _, s in v}
    for kind, all_ in expected.items():
        all_ = {k: v for k, v in all_.items() if len(v) > 1 or kind in ("damaged", "pictures")}
        missing = [(k, s) for k, v in all_.items() for s in v if (k, s) not in covered[kind]]
        kinds[kind]["members expected"] = sum(map(len, all_.values()))
        kinds[kind]["members missing"] = len(missing)
        kinds[kind]["of these in another kind of collection"] = sum(s in anywhere for _, s in missing)
        if show:
            print("MISSING", kind, Counter(k for k, _ in missing).most_common(12))
    out["kinds"] = {k: dict(v) for k, v in kinds.items()}
    out["common"] = dict(Counter(c["what"] for c in r.get("common", [])))
    out["undecided files"] = len(r.get("undecided", []))

    # What a person has to go through, counted and not observed.
    in_any = {sha[m["file"]] for c in r["collections"] for m in c["members"]}
    lone = sum(s not in in_any for s in sha.values())
    names = json.loads((review / "names.json").read_text())["files"]
    strong = [c for c in r["collections"] if c["strength"] == "proven"]
    out["review"] = {"files one by one": len(names), "with a proposed name by themselves": sum(bool(f["proposal"].get("name")) for f in names),
                     "different contents": r["summary"]["contents"], "collections": len(r["collections"]), "of these proven": len(strong),
                     "files in no collection": lone, "copies that need no look of their own": len(names) - r["summary"]["contents"],
                     "decisions per 100 files": round(100 * (len(r["collections"]) + lone) / len(names), 1),
                     "decisions per 100 files, without proven ones": round(100 * (len(r["collections"]) - len(strong) + lone) / len(names), 1)}

    # Joining everything, against keeping kinds apart.
    pairs = [(sha[c["members"][0]["file"]], sha[m["file"]]) for c in r["collections"] for m in c["members"][1:]]
    rel = json.loads((review / "relations.json").read_text())
    loose = pairs + [(sha[x["from"]], sha[x["to"]]) for x in rel["relations"] if x.get("to")]
    for g in ("templates", "passages", "sharedIds"):
        loose += [(sha[x["files"][0]], sha[i]) for x in rel.get(g) or [] for i in x["files"][1:]]
    loose += [(sha[x["in"][0]["file"]], sha[w["file"]]) for x in rel.get("shared") or [] for w in x["in"][1:]]

    def mixed(sets):
        sets = [s for s in sets if len(s) > 1]
        bad = [s for s in sets if not set.intersection(*(projects[x] for x in s))]
        return dict(groups=len(sets), over_several_projects=len(bad), files_in_those=sum(map(len, bad)), largest=max(map(len, sets), default=0))
    links = defaultdict(set)
    for c in r["collections"]:
        if c["kind"] != "equal-files":
            for m in c["members"][1:]:
                links[frozenset((sha[c["members"][0]["file"]], sha[m["file"]]))].add(c["kind"])
    two = components([tuple(k) for k, v in links.items() if len(v) > 1 and len(k) == 2])
    whole = defaultdict(set)
    for s, ps in projects.items():
        for p in ps:
            whole[p].add(s)
    best = lambda sets: round(sum(max((len(g & w) for g in sets), default=0) / len(w) for p, w in whole.items() if p != "papers") / max(1, len(whole) - 1), 3)
    joined, everything = components(pairs), components(loose)
    out["projects, an experiment"] = {"collections as they are": mixed([{sha[m["file"]] for m in c["members"]} for c in r["collections"] if c["kind"] != "equal-files"]),
                                      "all collections joined": mixed(joined) | dict(largest_share_of_a_project=best(joined)),
                                      "all relations joined": mixed(everything) | dict(largest_share_of_a_project=best(everything)),
                                      "joined where two kinds agree": mixed(two) | dict(largest_share_of_a_project=best(two))}

    # The plan, with no decision made.
    cost["plan"] = run(program, "collections", "plan", "--dir", review, "--quiet")[0]
    one = (review / "plan.json").read_bytes()
    run(program, "collections", "plan", "--dir", review, "--quiet", "--again")
    cost["check"] = run(program, "collections", "check", "--dir", review, "--quiet")[0]
    p = json.loads(one)
    places = [(x["folder"] + "/" + x["filename"]).lower() for x in p["items"] if x["action"] == "place"]
    after = {q.name: digest(q.read_bytes()) + str(q.stat().st_mtime_ns) for q in (WORK / half).iterdir()}
    out["plan"] = {"files": len(p["items"]), "every file once": sorted(x["id"] for x in p["items"]) == sorted(path), "not in the plan": len(p.get("left", [])), "places": len(places), "places used twice": len(places) - len(set(places)),
                   "numbered because taken": sum("collided" in x for x in p["items"]), "to choose": sum(x["action"] == "choose" for x in p["items"]), "folders": len({x["folder"] for x in p["items"]}),
                   "same twice": one == (review / "plan.json").read_bytes(), "check": cost["check"]["exit"], "sources unchanged": before == after}
    cost["bytes"] = {f.name: f.stat().st_size for f in sorted(review.iterdir())}
    return out


def scale(program):
    """Reports as analyze and relate write them, about files that hold only zeros,
    so the plan can compare their sizes but not their contents."""
    versions = json.loads((WORK / "dev-review/relations.json").read_text())["versions"]
    possible = lambda what: dict(what=what, strength="possible", because=["made up"])
    evidence = dict(what="made up", origin="compared", at="the text", by="x")
    rel = lambda a, b, what: {"from": a, "to": b, "type": "text-within", "strength": "possible", "evidence": [evidence], "reading": possible(what)}
    shapes = {
        "mixed": lambda n, ids: dict(families=[dict(id=f"versions-{i}", files=ids[i:i + 5], order="none", ordered=0, pairs=0, reading=possible("versions")) for i in range(0, n // 2, 5)],
                                     relations=[rel(ids[i + 1], ids[i], "part-of") for i in range(n // 2, n - 1, 2)] + [rel(ids[i], ids[i + 7], "cut-off") for i in range(0, n - 7, 10)]),
        "one family": lambda n, ids: dict(families=[dict(id="versions-1", files=ids, order="none", ordered=0, pairs=0, reading=possible("versions"))]),
        "one center": lambda n, ids: dict(relations=[rel(i, ids[0], "cut-off") for i in ids[1:]]),
        "copies, groups of 20": None, "all equal": None}
    out = {}
    folder = WORK / "scale-review"
    folder.mkdir(exist_ok=True)
    made = WORK / "scale-files"
    made.mkdir(exist_ok=True)
    for i in range(100_000):
        path = f"{made}/{i:06d}.pdf"
        if not os.path.exists(path):
            with open(path, "wb") as f:
                f.truncate(1000)
    for n in (1000, 10_000, 100_000):
        for shape, make in shapes.items():
            ids = [f"{i:016x}" for i in range(n)]
            of = lambda i: i // 20 if shape == "copies, groups of 20" else 0 if shape == "all equal" else i
            files = []
            for i, x in enumerate(ids):
                title = f"Survey of the {'northern southern eastern western central'.split()[i % 5]} district number {i // 5}"
                p = dict(name=title.lower().replace(" ", "-"), filename=title.lower().replace(" ", "-") + ".pdf", level="descriptive", basis="file", confidence="high", review="check", support=[f'title: "{title}", written in the file'], shares=1) if i % 3 == 0 else dict(level="unidentified", review="none", shares=0)
                files.append(dict(id=x, path=f"{made}/{i:06d}.pdf", bytes=1000, sha256=digest(str(of(i))), extension="pdf", format="application/pdf", finding="named", proposal=p, stages=[]))
            for f in folder.iterdir():
                f.unlink()  # made here
            (folder / "names.json").write_text(json.dumps(dict(schema="analysis-1", complete=True, files=files)))
            (folder / "relations.json").write_text(json.dumps(dict(schema="relations-1", complete=True, versions=versions, files=[dict(id=f["id"], path=f["path"], bytes=1000) for f in files]) | (make(n, ids) if make else {})))
            built, _ = run(program, "collections", "build", "--dir", folder, "--quiet", "--verify", "none")
            listed, text = run(program, "collections", "list", "--dir", folder, "--limit", 5)
            decided, _ = run(program, "collections", "accept", "--dir", folder, text.split()[0])
            planned, _ = run(program, "collections", "plan", "--dir", folder, "--quiet", "--verify", "size")
            checked, _ = run(program, "collections", "check", "--dir", folder, "--quiet", "--verify", "size")
            r = json.loads((folder / "collections.json").read_text())
            size = {f.name: round(f.stat().st_size / 1e6, 2) for f in folder.iterdir()}
            out[f"{shape}, {n}"] = dict(build=built, reopen=listed, accept=decided, plan=planned, check=checked, collections=len(r["collections"]), members=r["summary"]["members"], input_mb=round(size["names.json"] + size["relations.json"], 1), report_mb=size["collections.json"], decisions_mb=size["decisions.json"], plan_mb=size["plan.json"])
    return out


def main():
    show = "--names" in sys.argv
    what, *rest = [a for a in sys.argv[1:] if a != "--names"]
    half = [a for a in rest if a in ("dev", "held")]
    program = str(Path(([a for a in rest if a not in half] or [WORK / "rn"])[0]).resolve())
    result = groups(program, half[0], show) if what == "groups" else scale(program)
    (WORK / f"result-{'-'.join([what, *half])}.json").write_text(json.dumps(result, indent=1) + "\n")
    print(json.dumps(result, indent=1))


if __name__ == "__main__":
    main()
