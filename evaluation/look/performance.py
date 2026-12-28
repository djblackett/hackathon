"""Measures time and memory of the local picture models for M5b.

    .m3-vision/venv/bin/python -P evaluation/look/performance.py devices     # card, part of the card, processor
    .m3-vision/venv/bin/python -P evaluation/look/performance.py encoder     # picture encoder, prompt and answer apart
    .m3-vision/venv/bin/python -P evaluation/look/performance.py endure 25   # rounds over the same pictures

Runs one server at a time, through the shipped worker except for "encoder".
Results go to .m3-vlm/runs/performance.json, one entry per measurement; what is
there already is not measured again.
"""

import base64
import http.client
import json
import os
import re
import signal
import socket
import statistics
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2]
WORK = ROOT / ".m3-vlm"
OUT = WORK / "runs/performance.json"
MODELS = ("qwen3.5-2b", "qwen3.5-4b", "gemma-4-e2b", "smolvlm2-2.2b")


def saved():
    return json.loads(OUT.read_text()) if OUT.exists() else {}


def save(key, value):
    all_ = saved()
    all_[key] = value
    part = OUT.with_suffix(".part")
    part.write_text(json.dumps(all_, indent=1))
    part.rename(OUT)
    print(key, json.dumps(value), flush=True)


def pictures(n):
    """Ordinary photos of the development half."""
    return [c for c in json.loads((WORK / "cases/dev.json").read_text()) if c["group"] == "coco" and c["stratum"] in ("unnamed", "category", "good photo name")][:n]


def forget(model):
    """Drops the model files from the file cache, for a cold start."""
    for f in (WORK / "models" / model).iterdir():
        if f.suffix == ".gguf":
            fd = os.open(f, os.O_RDONLY)
            os.posix_fadvise(fd, 0, 0, os.POSIX_FADV_DONTNEED)
            os.close(fd)


class Watch(threading.Thread):
    """Samples the server's memory and the graphics card until stopped."""

    def __init__(self):
        super().__init__(daemon=True)
        self.rss = self.anon = self.high = self.card = 0
        self.series, self.over = [], threading.Event()
        self.idle = self.used()

    @staticmethod
    def used():
        r = subprocess.run(["nvidia-smi", "--query-gpu=memory.used", "--format=csv,noheader,nounits"], capture_output=True, text=True)
        return int(r.stdout.split()[0]) if r.returncode == 0 else 0

    def run(self):
        while not self.over.wait(0.5):
            now = 0
            for p in Path("/proc").iterdir():
                if not p.name.isdigit():
                    continue
                try:
                    if (p / "comm").read_text().strip() != "llama-server":
                        continue
                    s = dict(re.findall(r"^(VmRSS|RssAnon|VmHWM):\s+(\d+)", (p / "status").read_text(), re.M))
                except OSError:
                    continue
                now = int(s.get("VmRSS", 0)) >> 10
                self.rss, self.anon, self.high = max(self.rss, now), max(self.anon, int(s.get("RssAnon", 0)) >> 10), max(self.high, int(s.get("VmHWM", 0)) >> 10)
            card = self.used()
            self.card = max(self.card, card)
            self.series.append((now, card))

    def stop(self):
        self.over.set()
        self.join()
        return dict(server_peak_mb=self.high, server_own_mb=self.anon, card_mb=max(0, self.card - self.idle))


def bench(files, *flags):
    """One run of the shipped worker with a fresh journal."""
    w = Watch()
    with tempfile.TemporaryDirectory() as d:
        w.start()
        r = subprocess.run([WORK / "bench-final", "-name", "p", "-out", d, *flags], input=json.dumps(files), capture_output=True, text=True, cwd=ROOT)
        memory = w.stop()
        if r.returncode:
            return None, dict(failed=r.stderr.strip().splitlines()[-1][:300], **memory), w, r.stderr
        return json.loads((Path(d) / "p.json").read_text()), memory, w, r.stderr


def device(key, model, *flags, n=8, cold=False):
    if key in saved():
        return
    if cold:
        forget(model)
    run, memory, _, _ = bench(pictures(n), "-model", model, *flags)
    if run:
        ms = sorted(a["wallMs"] for a in run["answers"])
        memory |= dict(load_ms=run["stats"]["loadMs"], median_ms=round(statistics.median(ms)), slowest_ms=ms[-1], read_ms=round(statistics.median(a["readMs"] for a in run["answers"])), write_ms=round(statistics.median(a["writeMs"] for a in run["answers"])), first_ms=run["answers"][0]["wallMs"], lowest=run["stats"]["lowest"])
    save(key, memory)


def devices():
    for m in MODELS:
        device(f"{m} card cold", m, cold=True)
        device(f"{m} card", m)
        device(f"{m} processor", m, "-device", "cpu", n=5)
    for layers in (8, 20):
        device(f"qwen3.5-4b {layers} layers", "qwen3.5-4b", "-layers", str(layers), n=5)
    for threads in (4, 16):
        device(f"qwen3.5-4b processor {threads} threads", "qwen3.5-4b", "-device", "cpu", "-threads", str(threads), n=5)


def endure(rounds="25"):
    """The same pictures again and again, without remembered answers."""
    model = MODELS[0]
    run, memory, w, log = bench(pictures(20), "-model", model, "-repeat", rounds, "-recycle", "200")
    if run:
        ms = [a["wallMs"] for a in run["answers"]]
        k = len(ms) // 5
        same = {}
        for a in run["answers"]:
            same.setdefault(a["id"], set()).add(a["raw"])
        served = [r for r, _ in w.series if r]
        fifth = max(1, len(served) // 5)
        memory |= dict(requests=len(ms), seconds=round(run["seconds"]), median_first_fifth_ms=statistics.median(ms[:k]), median_last_fifth_ms=statistics.median(ms[-k:]), rss_first_fifth_mb=round(statistics.median(served[:fifth])), rss_last_fifth_mb=round(statistics.median(served[-fifth:])), starts=run["stats"]["starts"], recycled=run["stats"].get("recycled", 0), crashes=run["stats"].get("crashes", 0), load_ms_all=run["stats"]["loadMs"], failures=sum(bool(a.get("problem")) for a in run["answers"]), pictures_with_one_answer=f"{sum(len(v) == 1 for v in same.values())}/{len(same)}", lowest=run["stats"]["lowest"])
    save(f"{model} endurance {rounds}", memory)


class Unix(http.client.HTTPConnection):
    def __init__(self, path):
        super().__init__("model")
        self.path = path

    def connect(self):
        self.sock = socket.socket(socket.AF_UNIX)
        self.sock.settimeout(180)
        self.sock.connect(self.path)


def encoder():
    """Starts the runtime with the shipped flags and reads the encoder's time from its log."""
    lib = (WORK / "models/runtime").resolve()
    for model in MODELS:
        for place in ("card", "processor"):
            key = f"{model} encoder {place}"
            if key in saved():
                continue
            weights = {("mmproj" in f.name): f for f in (WORK / "models" / model).glob("*.gguf")}
            with tempfile.TemporaryDirectory() as d:
                sock, log = f"{d}/s.sock", open(f"{d}/log", "w+")
                env = dict(PATH="/usr/bin:/bin", LD_LIBRARY_PATH=f"{lib}:{lib}/cuda_v13:/usr/lib/wsl/lib", GGML_BACKEND_PATH=str(lib / "cuda_v13/libggml-cuda.so"), CUDA_CACHE_PATH=str(WORK / "models/gpu-cache"))
                where = [] if place == "card" else ["--no-mmproj-offload"]  # only the encoder moves
                p = subprocess.Popen(["unshare", "--user", "--map-root-user", "--net", lib / "llama-server", "-m", weights[False], "--mmproj", weights[True], "--host", sock, "-c", "2048", "-np", "1", "-b", "512", "-ub", "512", "--cache-ram", "0", "--ctx-checkpoints", "0", "--offline", "--no-webui", "--jinja", "--fit", "off", "-ngl", "999", "-lv", "4", *where], env=env, stdout=log, stderr=subprocess.STDOUT, start_new_session=True)
                try:
                    rows = [ask(p, sock, c["source"]) for c in pictures(8)]
                    log.flush()
                    text = Path(f"{d}/log").read_text()
                    # The log's clock: minutes.seconds.milliseconds.microseconds.
                    at = lambda m: (int(m[1]) * 60 + int(m[2])) * 1000 + int(m[3]) + int(m[4]) / 1000
                    clock = r"(?m)^(\d+)\.(\d+)\.(\d+)\.(\d+) .*"
                    begun, ended = [at(m) for m in re.finditer(clock + "encoding mtmd batch", text)], [at(m) for m in re.finditer(clock + "image decoded", text)]
                    encode = [y - x for x, y in zip(begun, ended)]
                    m = lambda k: round(statistics.median(r[k] for r in rows))
                    save(key, dict(encode_ms=round(statistics.median(encode)) if len(encode) == len(rows) else None, read_ms_with_encoding=m("prompt_ms"), write_ms=m("predicted_ms"), wall_ms=m("wall"), tokens=m("prompt_n")))
                except (OSError, KeyError, RuntimeError) as e:
                    save(key, dict(failed=repr(e)[:200]))
                finally:
                    if p.poll() is None:
                        os.killpg(p.pid, signal.SIGKILL)
                    p.wait()


def ask(p, sock, picture):
    from PIL import Image
    import io

    with Image.open(picture) as im:
        im = im.convert("RGB")
        im.thumbnail((384, 384))
        b = io.BytesIO()
        im.save(b, "JPEG", quality=90)
    for _ in range(600):
        if p.poll() is not None:
            raise RuntimeError("the server stopped")
        try:
            c = Unix(sock)
            c.request("GET", "/health")
            if c.getresponse().status == 200:
                break
        except OSError:
            pass
        time.sleep(0.2)
    body = dict(messages=[dict(role="user", content=[dict(type="image_url", image_url=dict(url="data:image/jpeg;base64," + base64.b64encode(b.getvalue()).decode())), dict(type="text", text="Name this picture in 2 to 7 plain words.")])], max_tokens=48, temperature=0, cache_prompt=False, chat_template_kwargs=dict(enable_thinking=False))
    t = time.time()
    c = Unix(sock)
    c.request("POST", "/v1/chat/completions", json.dumps(body), {"Content-Type": "application/json"})
    r = json.loads(c.getresponse().read())
    return dict(r["timings"], wall=round(1000 * (time.time() - t)))


if __name__ == "__main__":
    globals()[sys.argv[1]](*sys.argv[2:])
