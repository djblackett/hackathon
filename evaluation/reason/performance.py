"""Speed and memory of local models on the requests this program sends.

    .m3-llm/bench requests -configs select:2,... < CASES > REQUESTS
    evaluation/reason/offline.sh python3 evaluation/reason/performance.py REQUESTS OUT MODEL...

One idle machine, one run. "Cold" means that the model is loaded from a file
the operating system still holds in memory. Use OLLAMA_NUM_PARALLEL=4 with
WORKERS=4 for the batch figure.
"""

import json
import os
import statistics
import subprocess
import sys
import threading
import time
import urllib.request
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

HOST = os.environ["OLLAMA_HOST"].removesuffix("/api/generate")
COUNT = int(os.environ.get("COUNT", 20))
WORKERS = int(os.environ.get("WORKERS", 1))


def post(path, body):
    r = urllib.request.Request(HOST + path, json.dumps(body).encode(), {"Content-Type": "application/json"})
    return json.loads(urllib.request.urlopen(r, timeout=600).read())


def ask(model, q, gpu=True, keep="5m"):
    options = dict(temperature=0, seed=1, num_predict=128, num_ctx=4096, repeat_penalty=1, presence_penalty=0, frequency_penalty=0)
    if not gpu:
        options["num_gpu"] = 0
    messages = [dict(role="system", content=q["system"]), dict(role="user", content=q["user"])]
    start = time.perf_counter()
    r = post("/api/chat", dict(model=model, think=False, stream=False, keep_alive=keep, format=q["schema"], options=options, messages=messages))
    return dict(wall=(time.perf_counter() - start) * 1000, load=r["load_duration"] / 1e6, read=r["prompt_eval_duration"] / 1e6, write=r["eval_duration"] / 1e6, tin=r["prompt_eval_count"], tout=r["eval_count"])


def unload():
    for m in json.loads(urllib.request.urlopen(HOST + "/api/ps").read())["models"]:
        post("/api/generate", dict(model=m["name"], keep_alive=0))
    for _ in range(100):
        if not json.loads(urllib.request.urlopen(HOST + "/api/ps").read())["models"]:
            break
        time.sleep(0.1)
    time.sleep(1)


class Watch:
    """Samples memory and load of the card and of the model's processes."""

    def __enter__(self):
        self.vram, self.gpu, self.ram, self.on = [], [], [], True
        self.cpu0, self.t0 = self.processes()[1], time.perf_counter()
        self.thread = threading.Thread(target=self.sample)
        self.thread.start()
        return self

    def processes(self):
        kb = ticks = 0
        for p in Path("/proc").glob("[0-9]*"):
            try:
                if "/ollama" in (p / "cmdline").read_text():
                    kb += int((p / "statm").read_text().split()[1]) * 4
                    ticks += sum(map(int, (p / "stat").read_text().rsplit(")", 1)[1].split()[11:13]))
            except (OSError, IndexError):
                pass
        return kb / 1024, ticks / os.sysconf("SC_CLK_TCK")

    def sample(self):
        while self.on:
            used, busy = subprocess.run(["nvidia-smi", "--query-gpu=memory.used,utilization.gpu", "--format=csv,noheader,nounits"], capture_output=True, text=True).stdout.split(",")
            self.vram.append(int(used))
            self.gpu.append(int(busy))
            self.ram.append(self.processes()[0])
            time.sleep(0.2)

    def __exit__(self, *_):
        self.cores = (self.processes()[1] - self.cpu0) / (time.perf_counter() - self.t0)
        self.on = False
        self.thread.join()

    def result(self, before):
        return dict(gpu_busy_percent=round(statistics.mean(self.gpu)), gpu_memory_mb=max(self.vram) - before, process_memory_mb=round(max(self.ram)), processor_cores=round(self.cores, 1))


def summary(rs, took):
    m = lambda k: round(statistics.median(r[k] for r in rs), 1)
    return dict(requests=len(rs), tokens_in=m("tin"), tokens_out=m("tout"), read_ms=m("read"), write_ms=m("write"), median_ms=m("wall"), requests_per_minute=round(60 * len(rs) / took, 1))


def main(requests, out, *models):
    qs = {}
    for l in open(requests):
        q = json.loads(l)
        qs.setdefault(q["config"], []).append(q)
    path = Path(out)
    result = json.loads(path.read_text()) if path.exists() else {}
    for model in models:
        r = result.setdefault(model, {})
        first = next(iter(qs.values()))
        if WORKERS > 1:
            ask(model, first[-1])
            start = time.perf_counter()
            with ThreadPoolExecutor(WORKERS) as pool:
                rs = list(pool.map(lambda q: ask(model, q), first[:COUNT]))
            r[f"{WORKERS} at once"] = summary(rs, time.perf_counter() - start)
        else:
            unload()
            before = int(subprocess.run(["nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits"], capture_output=True, text=True).stdout)
            cold = [ask(model, first[0])]
            unload()
            cold.append(ask(model, first[0]))
            r["cold"] = dict(load_ms=[round(c["load"]) for c in cold], first_answer_ms=[round(c["wall"]) for c in cold])
            for config, q in qs.items():
                with Watch() as w:
                    start = time.perf_counter()
                    rs = [ask(model, x) for x in q[:COUNT]]
                    took = time.perf_counter() - start
                r[config] = summary(rs, took) | w.result(before)
            if os.environ.get("CPU"):
                unload()
                ask(model, first[-1], gpu=False)
                with Watch() as w:
                    start = time.perf_counter()
                    rs = [ask(model, x, gpu=False) for x in first[: max(4, COUNT // 4)]]
                    took = time.perf_counter() - start
                r["processor only"] = summary(rs, took) | dict(w.result(before), gpu_memory_mb=None, gpu_busy_percent=None)
        print(model, json.dumps(r), flush=True)
        path.write_text(json.dumps(result, indent=1))


if __name__ == "__main__":
    main(*sys.argv[1:])
