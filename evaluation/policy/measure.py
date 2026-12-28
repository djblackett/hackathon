"""Runs and scores M5c. Everything runs on this computer.

    python3 -P evaluation/policy/measure.py files             # chooses the files
    .m3-vision/venv/bin/python -P evaluation/policy/measure.py run held
    .m3-vision/venv/bin/python -P evaluation/policy/measure.py checks
    .m3-vision/venv/bin/python -P evaluation/policy/measure.py publish   # evaluation/results/m5c.json

.m3-policy/bin holds "recovername-m5b", built from commit 43491bf, and the
"recovername" under test. The settings of the profiles were chosen on "tune"
and frozen before "held" was run. The held pictures are those of M5b, which
chose the model and the question on other files.
"""

import hashlib
import json
import os
import random
import re
import signal
import subprocess
import sys
import threading
import time
from collections import Counter
from pathlib import Path

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1]
WORK = ROOT / ".m3-policy"
RUNS = WORK / "runs"
NEW, OLD = str(WORK / "bin/recovername"), str(WORK / "bin/recovername-m5b")
LABELS = ["--vision-dir", ".m3-vision/install"]
MODEL = ["--vlm-dir", ".m3-vlm/models"]
SECOND = ["--ocr-command", ".m3-ocr/venv/bin/python -P evaluation/ocr/worker.py small"]
WORKERS = ["--workers", "6"]
ENV = dict(os.environ, PATH=f"{ROOT}/.m3-ocr/shim:{os.environ['PATH']}", TESSDATA_PREFIX=str(ROOT / ".m3-ocr/tessdata"))


def files():
    rng = random.Random(53)
    pictures = lambda n: [c["source"].split("/hackathon/")[1] for c in json.loads((ROOT / f".m3-vlm/cases/{n}.json").read_text())]
    under = lambda d: sorted(str(p.relative_to(ROOT)) for p in (ROOT / d).iterdir() if p.is_file())
    tune = pictures("dev") + rng.sample((ROOT / ".m3-fusion/tune-short.list").read_text().split(), 60)
    groups = {}
    for r in json.loads((ROOT / ".m3-ocr/manifest.json").read_text()):
        if r["split"] == "held" and (ROOT / ".m3-ocr" / r["path"]).exists():
            groups.setdefault("altered" if "alteration" in r else r["group"], []).append(".m3-ocr/" + r["path"])
    held = pictures("held")
    for g in sorted(groups):
        held += rng.sample(sorted(groups[g]), min(12, len(groups[g])))
    held += [p for p in under(".m3-ocr/files/webp-m3a") if p.endswith(".webp")]
    held += rng.sample(under(".m3-fusion/files/m3a"), 60) + under(".m3-ocr/files/damaged") + under(".m3-ocr/files/pdf-hostile")
    for name, paths in (("tune", tune), ("held", held)):
        paths = list(dict.fromkeys(paths))
        (WORK / f"{name}.list").write_text("\n".join(paths))
        print(name, len(paths))


def listed(split):
    return (WORK / f"{split}.list").read_text().split()


def tree(pid):
    """Memory of a program and everything it started, in MB."""
    children, held = {}, {}
    for p in Path("/proc").iterdir():
        if p.name.isdigit():
            try:
                stat = (p / "stat").read_text().rsplit(")", 1)[1].split()
                children.setdefault(int(stat[1]), []).append(int(p.name))
                held[int(p.name)] = int(stat[21]) * os.sysconf("SC_PAGE_SIZE") >> 20
            except (OSError, IndexError):
                pass
    total, queue = 0, [pid]
    while queue:
        p = queue.pop()
        total += held.get(p, 0)
        queue += children.get(p, [])
    return total


def graphics():
    try:
        out = subprocess.run(["nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits"], capture_output=True, text=True, timeout=10)
        return int(out.stdout.split()[0])
    except (OSError, ValueError, IndexError, subprocess.TimeoutExpired):
        return 0


def execute(args, env=ENV, stop_after=None):
    """Runs one command and measures it. The report comes back parsed."""
    idle, peak, stop = graphics(), Counter(), threading.Event()
    begin = time.time()
    p = subprocess.Popen(args, cwd=ROOT, env=env, stdout=subprocess.PIPE, stderr=subprocess.PIPE)

    def watch():
        while not stop.wait(1):
            peak["memory_mb"] = max(peak["memory_mb"], tree(p.pid))
            peak["graphics_mb"] = max(peak["graphics_mb"], graphics() - idle)
            if stop_after and time.time() - begin > stop_after:
                p.send_signal(signal.SIGINT)
                return

    w = threading.Thread(target=watch)
    w.start()
    out, err = p.communicate()
    stop.set()
    w.join()
    cost = dict(seconds=round(time.time() - begin, 1), exit=p.returncode, **peak)
    if p.returncode not in (0, 3):
        raise SystemExit(f"{args[:4]} failed: {err.decode()[-400:]}")
    return json.loads(out), cost


def room(wanted=9000):
    """Waits until Windows can promise enough memory, so that a method is not
    cut short by other programs. Elsewhere it returns at once."""
    ask = "[int]((Get-CimInstance Win32_OperatingSystem).FreeVirtualMemory/1024)"
    while True:
        try:
            free = int(subprocess.run(["powershell.exe", "-NoProfile", "-Command", ask], capture_output=True, text=True, timeout=30).stdout)
        except (OSError, ValueError, subprocess.TimeoutExpired):
            return
        if free >= wanted:
            return
        time.sleep(20)


def analyze(profile, *more, paths, **kw):
    if profile != "fast" and "900000" not in more:
        room()
    gpu = [] if profile == "fast" else MODEL + ([] if "--device" in more else ["--device", "gpu"])
    return execute([NEW, "analyze", "--json", "--quiet", "--profile", profile, *LABELS, *WORKERS, *gpu, *more, *paths], **kw)


def run(split, *only):
    """One method after another, so that the times are comparable."""
    paths = listed(split)
    costs = json.loads((RUNS / f"{split}-cost.json").read_text()) if (RUNS / f"{split}-cost.json").exists() else {}
    todo = list(only or ("m4c", "m5b", "fast", "balanced", "deep"))
    while todo:
        name = todo.pop(0)
        out = RUNS / f"{split}-{name}.json"
        if name == "m5b":
            room()
        if name == "m4c":
            report, cost = execute([OLD, "suggest", "--ocr", "--vision", "--json", *LABELS, *WORKERS, *paths])
        elif name == "m5b":
            report, cost = execute([OLD, "escalate", "--look", "--device", "gpu", "--json", *MODEL, str(RUNS / f"{split}-m4c.json")])
        else:
            report, cost = analyze(name, *(SECOND if name == "deep" else []), paths=paths)
        if any("memory" in w for w in [report.get("stopped") or "", *report.get("incomplete", [])]):
            print(name, "stopped for memory; it runs again", cost, flush=True)
            todo.insert(0, name)
            continue
        out.write_text(json.dumps(report))
        costs[name] = cost
        (RUNS / f"{split}-cost.json").write_text(json.dumps(costs))
        print(name, cost, flush=True)


def without_card():
    """The model folder with a runtime that has no graphics library."""
    folder, real = WORK / "nocard", (ROOT / ".m3-vlm/models/runtime").resolve()
    if not folder.exists():
        (folder / "runtime").mkdir(parents=True)
        (folder / "qwen3.5-2b").symlink_to(ROOT / ".m3-vlm/models/qwen3.5-2b")
        for f in real.iterdir():
            if f.is_file():
                os.link(f.resolve(), folder / "runtime" / f.name)
    return str(folder)


def names(report):
    """What must not change between runs."""
    keep = lambda p: {k: p.get(k) for k in ("name", "level", "basis", "review", "conflicts", "support", "alternatives")}
    return [(f["path"], f["finding"], keep(f["proposal"])) for f in report["files"]]


def brief(report, cost):
    s = report["summary"]
    did = lambda k: s["stages"].get(k, {}).get("did", {})
    return dict(cost, complete=report["complete"], incomplete=report.get("incomplete", []), named=s["named"], unnamed=s["unnamed"], failed=s["failed"], not_examined=s["files"] - s["examined"], label=did("label"), read=did("read"), describe=did("describe"))


def checks():
    """Limits, missing parts, interruption and repetition, on a few files."""
    paths = random.Random(7).sample(listed("held"), 70)
    before = {p: hashlib.sha256((ROOT / p).read_bytes()).hexdigest() for p in paths}
    out = dict(files=len(paths))
    whole, cost = analyze("balanced", paths=paths)
    out["reference"] = brief(whole, cost)
    again, cost = analyze("balanced", "--workers", "2", paths=paths)
    out["again_with_2_workers"] = dict(brief(again, cost), same_names=names(again) == names(whole))
    r, cost = analyze("balanced", "--budget", "6s", paths=paths)
    out["budget_6s"] = brief(r, cost)
    r, cost = analyze("balanced", "--max-pictures", "5", paths=paths)
    out["at_most_5_pictures"] = brief(r, cost)
    r, cost = analyze("balanced", "--keep-free", "900000", paths=paths[:20])
    out["too_little_memory"] = brief(r, cost)

    journal = RUNS / "checks.journal"
    journal.unlink(missing_ok=True)
    keep = ["--journal", str(journal)]
    r, cost = analyze("balanced", *keep, paths=paths, stop_after=9)
    out["interrupted_after_9s"] = brief(r, cost)
    r, cost = analyze("balanced", *keep, paths=paths)
    out["resumed"] = dict(brief(r, cost), same_names=names(r) == names(whole))
    r, cost = analyze("balanced", *keep, paths=paths)
    out["nothing_left_to_do"] = dict(brief(r, cost), same_names=names(r) == names(whole))
    journal.unlink()

    bare = dict(ENV, PATH="/usr/bin:/bin" if not any(Path(d, "tesseract").exists() for d in ("/usr/bin", "/bin")) else "/nonexistent")
    nothing = ["--vision-dir", "/nonexistent"]
    for name, args, env in (
        ("only_go", ["fast", *nothing], bare),
        ("with_tesseract", ["fast", *nothing], ENV),
        ("with_labels", ["fast"], bare),
        ("with_both", ["fast"], ENV),
        ("no_graphics_card", ["balanced", "--vlm-dir", without_card()], ENV),
        ("on_the_processor", ["balanced", "--device", "cpu"], ENV),
    ):
        r, cost = analyze(*args, paths=paths, env=env)
        out[name] = brief(r, cost)
        print(name, out[name], flush=True)
    p = subprocess.run([NEW, "analyze", "--require", "labels", *nothing, paths[0]], cwd=ROOT, env=ENV, capture_output=True)
    out["required_part_missing"] = dict(exit=p.returncode, printed_a_report=bool(p.stdout))
    out["inputs_unchanged"] = all(hashlib.sha256((ROOT / p).read_bytes()).hexdigest() == h for p, h in before.items())
    (RUNS / "checks.json").write_text(json.dumps(out, indent=1))
    print(json.dumps(out, indent=1))


def scored(split):
    import verdicts as v

    answers = v.Answers(split)
    load = lambda n: json.loads((RUNS / f"{split}-{n}.json").read_text())
    short = lambda d: {k.split("/hackathon/")[-1]: x for k, x in d.items()}
    base = v.from_suggest(load("m4c"))
    methods = dict(m4c=short(base), m5b=short(v.from_escalate(load("m5b"), base)))
    reports = {n: load(n) for n in ("fast", "balanced", "deep")}
    methods.update({n: short(v.from_analyze(r)) for n, r in reports.items()})
    return v, answers, methods, reports


def publish():
    out = dict(
        version="m5c",
        note="Names are compared with captions, classes, scenes, labels and headings published with the datasets. No model judged an answer and nobody rated the names. 'unknown' means that the annotations do not say. Files without annotations count for coverage only.",
        machine="i7-12700K, 32 GB, GTX 1660 Ti 6 GB, Linux under WSL2",
    )
    for split in ("tune", "held"):
        v, answers, methods, reports = scored(split)
        base, costs = methods["m4c"], json.loads((RUNS / f"{split}-cost.json").read_text())
        kinds = Counter(answers.kind(p) for p in base)
        block = dict(files=len(base), kinds=dict(kinds), methods={})
        for n, m in methods.items():
            t = dict(v.table(answers, m, base), cost=costs.get(n))
            t["by_kind"] = {k: {x: y for x, y in v.table(answers, {p: a for p, a in m.items() if answers.kind(p) == k}, base).items() if x not in ("basis", "files")} for k in kinds}
            if n in reports:
                r = reports[n]
                s = r["summary"]
                t["summary"] = {k: s[k] for k in ("examined", "named", "unnamed", "failed", "limited", "copies", "damaged", "disputed", "findings", "review", "stages")}
                t["complete"] = r["complete"]
                # How often each kind of support was right, where the annotations say.
                t["right_by_basis"] = {b: dict(Counter(answers.judge(p, a["name"]) for p, a in m.items() if a["basis"] == b and (p in answers.pictures or p in answers.pages))) for b in ("file", "labels", "model")}
                t["right_by_review"] = {c: dict(Counter(answers.judge(p, a["name"]) for p, a in m.items() if a["review"] == c and (p in answers.pictures or p in answers.pages))) for c in ("confirm", "check")}
                if r.get("model"):
                    t["model"] = {k: r["model"].get(k) for k in ("model", "device", "requests", "starts", "crashes", "loadMs", "peakMb", "offline")}
            block["methods"][n] = t
        out[split] = block
    out["checks"] = json.loads((RUNS / "checks.json").read_text())
    text = json.dumps(out, indent=1) + "\n"
    if re.search(r"/home/|\.(?:jpg|png|webp|pdf)\b", text):
        raise SystemExit("the results hold paths; nothing was written")
    (ROOT / "evaluation/results/m5c.json").write_text(text)
    print(len(text) >> 10, "KB")


if __name__ == "__main__":
    sys.path.insert(0, str(HERE))
    RUNS.mkdir(parents=True, exist_ok=True)
    globals()[sys.argv[1]](*sys.argv[2:])
