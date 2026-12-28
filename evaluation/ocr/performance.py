"""Time, memory and scaling of local recognition on an otherwise idle machine.

    performance.py start|scale|threads|engines|gpu     prints JSON

Uses a fixed tuning workload of 60 files. Memory is the largest sum of
proportional set sizes over the process tree, sampled every 50 ms.
"""

import json
import os
import resource
import statistics
import subprocess
import sys
import threading
import time
from pathlib import Path

sys.path.insert(0, str(Path(__file__).resolve().parent))
from evaluate import POLICIES, ROOT, WORKER, env, manifest


def workload(n=60):
    """The same share of each kind in every run: forms, receipts, photos, screens, PDFs."""
    take = {"form-en": 10, "form-fr": 6, "receipt": 8, "photo-text": 10, "photo-plain": 10, "screenshot": 6, "pdf": 10}
    out = []
    for g, k in take.items():
        out += [str(ROOT / r["path"]) for r in manifest(["tune"]) if r["group"] == g][:k]
    return out[:n]


def tree(pid):
    todo, out = [pid], []
    while todo:
        p = todo.pop()
        out.append(p)
        try:
            for t in os.listdir(f"/proc/{p}/task"):
                todo += map(int, Path(f"/proc/{p}/task/{t}/children").read_text().split())
        except OSError:
            pass
    return out


def pss(pid):
    total = 0
    for p in tree(pid):
        try:
            total += next(int(l.split()[1]) for l in open(f"/proc/{p}/smaps_rollup") if l.startswith("Pss:"))
        except (OSError, StopIteration):
            pass
    return total


def measure(args, paths, environment=None):
    before = resource.getrusage(resource.RUSAGE_CHILDREN)
    start = time.perf_counter()
    p = subprocess.Popen([ROOT / "bin/probe", *args], stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, env=environment or env())
    peak, done = [0], threading.Event()

    def watch():
        while not done.wait(0.05):
            peak[0] = max(peak[0], pss(p.pid))

    w = threading.Thread(target=watch)
    w.start()
    out, _ = p.communicate("\n".join(paths).encode())
    done.set()
    w.join()
    seconds = time.perf_counter() - start
    after = resource.getrusage(resource.RUSAGE_CHILDREN)
    cpu = after.ru_utime + after.ru_stime - before.ru_utime - before.ru_stime
    rows = [json.loads(l) for l in out.splitlines()]
    times = sorted((r["reading"] or {}).get("millis", 0) for r in rows)
    calls = [s["millis"] for r in rows for s in ((r["reading"] or {}).get("steps") or []) if s["action"] in ("read", "retry")]
    return dict(files=len(rows), seconds=round(seconds, 2), files_per_minute=round(60 * len(rows) / seconds), cpu_seconds=round(cpu, 1), busy_cores=round(cpu / seconds, 1),
                median_ms=statistics.median(times), p95_ms=times[int(len(times) * 0.95)], max_ms=times[-1], engine_calls=len(calls), engine_median_ms=statistics.median(calls) if calls else None, peak_mb=round(peak[0] / 1024))


def once(command, data, repeat=5):
    out = []
    for _ in range(repeat):
        t = time.perf_counter()
        subprocess.run(command, input=data, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, env=dict(env(), OMP_THREAD_LIMIT="1"), check=True)
        out.append((time.perf_counter() - t) * 1000)
    return round(statistics.median(out))


def start():
    """Time to a first answer on a tiny blank picture, which is all start-up."""
    import base64

    blank = b"P5\n64 64\n255\n" + b"\xff" * 4096
    ask = json.dumps(dict(width=64, height=64, pixels=base64.b64encode(b"\xff" * 4096).decode())).encode() + b"\n"
    out = {"tesseract eng": once(["tesseract", "stdin", "stdout", "-l", "eng"], blank), "tesseract eng+fra": once(["tesseract", "stdin", "stdout", "-l", "eng+fra"], blank)}
    for k in ("tiny", "small", "latin"):
        out["ppocr " + k] = once((WORKER + k).split(), ask, 3)
    return out


def scale():
    files = workload()
    return {n: measure(["-workers", str(n)], files) for n in (1, 2, 4, 8, 16)}


def threads():
    """One file at a time, as the older scan runs, with one or four threads."""
    files = [str(ROOT / r["path"]) for r in manifest(["tune"]) if r["group"] in ("form-en", "document")][:20]
    out = {}
    for n in ("1", "4"):
        before, t = resource.getrusage(resource.RUSAGE_CHILDREN), time.perf_counter()
        for f in files:
            subprocess.run(["tesseract", f, "stdout", "-l", "eng"], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL, env=dict(env(), OMP_THREAD_LIMIT=n), check=True)
        s, after = time.perf_counter() - t, resource.getrusage(resource.RUSAGE_CHILDREN)
        out[n + " threads"] = dict(files=len(files), seconds=round(s, 1), cpu_seconds=round(after.ru_utime + after.ru_stime - before.ru_utime - before.ru_stime, 1))
    return out


def engines(names="tiny,small", workers="4"):
    files = workload()
    return {k: measure(["-workers", workers, *POLICIES[k]], files) for k in names.split(",")}


def gpu():
    """Exploratory. Needs .m3-ocr/venv-gpu with onnxruntime-gpu. One worker."""
    files = workload()[::3]
    fast = WORKER.replace("/venv/", "/venv-gpu/") + "gpu"
    return {"cpu": measure(["-workers", "1", "-alone", "-command", WORKER + "small"], files), "gpu": measure(["-workers", "1", "-alone", "-command", fast], files)}


if __name__ == "__main__":
    print(json.dumps(globals()[sys.argv[1]](*sys.argv[2:]), indent=1))
