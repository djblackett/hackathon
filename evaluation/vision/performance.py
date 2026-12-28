"""Speed and memory of the real worker and of the whole program.

    $PY -P evaluation/vision/performance.py matrix       about 3 minutes
    $PY -P evaluation/vision/performance.py batches CPU_DIR GPU_DIR

Run it on an otherwise idle machine. `matrix` talks to vision-worker through
its own protocol. `batches` times `recovername vision` on folders of 100, 1,000
and 10,000 links; pictures repeat, which is fine for speed and says nothing
about accuracy. Memory is the peak resident size, video memory the growth that
nvidia-smi reports.
"""

import base64
import json
import os
import re
import subprocess
import sys
import tempfile
import threading
import time
from pathlib import Path

import numpy as np

sys.path.insert(0, str(Path(__file__).resolve().parent))
import models
from models import MODELS, ROOT

WORKER = ROOT / "bin/vision-worker"
RUNTIME = {"cpu": ROOT / "install/libonnxruntime.so", "cuda": ROOT / "install-gpu/libonnxruntime.so"}
CUDA = os.path.realpath(ROOT / "install-gpu/cuda")
VARIANTS = {"siglip2-b32-256": (256, ["vision_model", "vision_model_fp16", "vision_model_q4", "vision_model_int8"]), "siglip2-b16-224": (224, ["vision_model", "vision_model_fp16", "vision_model_q4", "vision_model_int8"])}


def gpu(field):
    r = subprocess.run(["nvidia-smi", f"--query-gpu={field}", "--format=csv,noheader,nounits"], capture_output=True, text=True)
    return float(r.stdout.split()[0])


class Watch:
    """Samples GPU load and memory, and CPU time and memory of processes."""

    def __init__(self, pids=()):
        self.pids, self.load, self.memory, self.stop = pids, [], [], threading.Event()
        self.before = gpu("memory.used")
        self.thread = threading.Thread(target=self.run)

    def cpu(self):
        tick = 0
        for p in self.pids:
            try:
                f = Path(f"/proc/{p}/stat").read_text().rsplit(")", 1)[1].split()
                tick += int(f[11]) + int(f[12])
            except OSError:
                pass
        return tick / os.sysconf("SC_CLK_TCK")

    def run(self):
        while not self.stop.wait(0.15):
            self.load.append(gpu("utilization.gpu"))
            self.memory.append(gpu("memory.used"))

    def __enter__(self):
        self.start, self.ticks = time.perf_counter(), self.cpu()
        self.thread.start()
        return self

    def __exit__(self, *_):
        self.seconds, self.used = time.perf_counter() - self.start, self.cpu() - self.ticks
        self.stop.set()
        self.thread.join()


class Worker:
    def __init__(self, folder, file, side, device, threads=0):
        self.before = gpu("memory.used") if device == "cuda" else 0
        self.start = time.perf_counter()
        command = [str(WORKER), "-library", str(RUNTIME[device]), "-model", str(MODELS / folder / (file + ".onnx")), "-side", str(side), "-device", device, "-threads", str(threads)]
        if device == "cuda":
            command += ["-cuda-libraries", CUDA]
        self.side = side
        self.p = subprocess.Popen(command, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.DEVNULL, text=True)
        a = self.call([])
        self.loaded = time.perf_counter() - self.start
        assert a.get("device") == device, a

    def call(self, pictures):
        self.p.stdin.write(json.dumps({"pictures": pictures}) + "\n")
        self.p.stdin.flush()
        a = json.loads(self.p.stdout.readline())
        assert "error" not in a, a
        return a

    def picture(self, seed=0):
        return base64.b64encode(np.random.default_rng(seed).integers(0, 256, 3 * self.side**2, np.uint8).tobytes()).decode()

    def peak(self):
        return round(int(re.search(r"VmHWM:\s+(\d+)", Path(f"/proc/{self.p.pid}/status").read_text())[1]) / 1024)

    def close(self):
        self.p.stdin.close()
        self.p.wait()


def measure(folder, file, side, device, batches=(1, 16), threads=0, seconds=1.2):
    w = Worker(folder, file, side, device, threads)
    out = dict(load_seconds=round(w.loaded, 2))
    x = w.picture()
    t = time.perf_counter()
    w.call([x])
    out["cold_start_seconds"] = round(w.loaded + time.perf_counter() - t, 2)
    for b in batches:
        w.call([x] * b)  # settles allocations for this size
        took, inside = [], []
        with Watch([w.p.pid]) as watch:
            while sum(took) < seconds or len(took) < 5:
                t = time.perf_counter()
                inside.append(w.call([x] * b)["millis"])
                took.append(time.perf_counter() - t)
        row = dict(median_ms=round(1000 * float(np.median(took)), 1), p95_ms=round(1000 * float(np.percentile(took, 95)), 1), pictures_per_second=round(b * len(took) / sum(took), 1),
                   transfer_ms_per_picture=round((1000 * float(np.median(took)) - float(np.median(inside))) / b, 2), cores=round(watch.used / watch.seconds, 1))
        if device == "cuda":
            row["gpu_percent"] = round(float(np.mean(watch.load[1:] or watch.load)))
        out[f"batch {b}"] = row
    out["peak_memory_mb"] = w.peak()
    if device == "cuda":
        out["video_memory_mb"] = round(gpu("memory.used") - w.before)
    w.close()
    return out


def copying():
    """Time to move one batch to the GPU, from the difference that a tensor
    already in video memory makes."""
    import onnxruntime as ort

    s = models.session(MODELS / "siglip2-b32-256/vision_model.onnx", "cuda")
    out = {}
    for b in (1, 16, 64):
        x = np.random.default_rng(0).random((b, 3, 256, 256), np.float32)
        there = ort.OrtValue.ortvalue_from_numpy(x, "cuda", 0)

        def bound():
            io = s.io_binding()
            io.bind_ortvalue_input("pixel_values", there)
            io.bind_output("pooler_output")
            s.run_with_iobinding(io)

        def plain():
            s.run(["pooler_output"], {"pixel_values": x})

        t = {}
        for name, f in (("host", plain), ("device", bound), ("host", plain), ("device", bound)):
            f()
            start = time.perf_counter()
            for _ in range(8):
                f()
            t.setdefault(name, []).append((time.perf_counter() - start) / 8)
        out[f"batch {b}"] = dict(run_ms=round(1000 * min(t["host"]), 2), copy_ms=round(1000 * max(0, min(t["host"]) - min(t["device"])), 2))
    return out


def together(count, device, threads=0):
    """Several workers at once, each busy with batches of 16."""
    ws = [Worker("siglip2-b32-256", "vision_model_q4", 256, device, threads) for _ in range(count)]
    x = ws[0].picture()
    done = [0] * count
    stop = time.perf_counter() + 2.5

    def busy(k):
        ws[k].call([x] * 16)
        while time.perf_counter() < stop:
            ws[k].call([x] * 16)
            done[k] += 16

    start = time.perf_counter()
    ts = [threading.Thread(target=busy, args=(k,)) for k in range(count)]
    [t.start() for t in ts]
    [t.join() for t in ts]
    rate = round(sum(done) / (time.perf_counter() - start), 1)
    [w.close() for w in ws]
    return rate


def others():
    """Latency of the specialists, for the routing estimate."""
    from PIL import Image

    im = Image.fromarray(np.random.default_rng(0).integers(0, 256, (480, 640, 3), np.uint8))
    out = {}
    for name in ("mobilenetv4", "efficientnet-b0", "places-r18", "dfine-n", "rfdetr-n", "ssd-mobilenet", "yolox-tiny", "clip-b32", "tinyclip-8m"):
        path, run = models.candidate(name)
        row = dict(megabytes=round(path.stat().st_size / 1e6, 1))
        for device in ("cpu", "cuda"):
            if name == "ssd-mobilenet" and device == "cuda":
                continue  # its control flow does not run there
            s = models.session(path, device)
            run(s, [im])
            t = []
            while sum(t) < 0.4 or len(t) < 5:
                a = time.perf_counter()
                run(s, [im])
                t.append(time.perf_counter() - a)
            row[device + "_ms"] = round(1000 * float(np.median(t)), 1)
        out[name] = row
    return out


def matrix():
    out = dict(cpu=re.search(r"model name\s*:\s*(.*)", Path("/proc/cpuinfo").read_text())[1], gpu=subprocess.run(["nvidia-smi", "--query-gpu=name,driver_version,memory.total", "--format=csv,noheader"], capture_output=True, text=True).stdout.strip(), models={})
    for folder, (side, files) in VARIANTS.items():
        for f in files:
            for device in ("cpu", "cuda"):
                row = measure(folder, f, side, device)
                row["megabytes"] = round((MODELS / folder / (f + ".onnx")).stat().st_size / 1e6, 1)
                out["models"][f"{folder} {f.removeprefix('vision_model').strip('_') or 'fp32'} {device}"] = row
                print(folder, f, device, row, file=sys.stderr, flush=True)
    out["batch_size"] = {d: {b: v for b, v in measure("siglip2-b32-256", "vision_model_q4", 256, d, (1, 4, 8, 16, 32, 64, 128) if d == "cuda" else (1, 4, 16, 32), seconds=0.8).items() if b.startswith("batch")} for d in ("cpu", "cuda")}
    out["threads"] = {t: measure("siglip2-b32-256", "vision_model_q4", 256, "cpu", (1, 16), t) for t in (1, 2, 4, 8, 12)}
    out["copy_to_gpu"] = copying()
    out["workers_together"] = {f"{d}, {n} at once" + (f", {t} threads each" if t else ""): together(n, d, t) for d, n, t in (("cpu", 1, 0), ("cpu", 2, 0), ("cpu", 2, 4), ("cpu", 4, 2), ("cuda", 1, 0), ("cuda", 2, 0))}
    fresh = {}
    for device in ("cpu", "cuda"):
        start = time.perf_counter()
        for _ in range(5):
            w = Worker("siglip2-b32-256", "vision_model_q4", 256, device)
            w.call([w.picture()])
            w.close()
        fresh[device] = round((time.perf_counter() - start) / 5, 2)
    out["seconds_per_picture_with_a_new_worker_each_time"] = fresh
    out["specialists"] = others()
    return out


def batches(cpu, gpu_dir, sizes=(100, 1000, 10000)):
    every = [ROOT / r["path"] for r in models.manifest() if r["group"] not in ("strange", "altered")]
    out = {}
    with tempfile.TemporaryDirectory(dir=ROOT) as tmp:
        for n in sizes:
            d = Path(tmp) / str(n)
            d.mkdir()
            order = np.random.default_rng(n).permutation(len(every))
            for k in range(n):
                p = every[order[k % len(every)]]
                os.link(p, d / f"{k:05}{p.suffix}")
            for device, folder in (("cuda", gpu_dir), ("cpu", cpu)):
                start = time.perf_counter()
                p = subprocess.Popen(["/usr/bin/time", "-f", "%M %U %S", str(ROOT / "bin/recovername"), "vision", "--always", "--json", "--vision-dir", folder, "--device", device, "--workers", "8", "--batch", "32", str(d)], stdout=subprocess.PIPE, stderr=subprocess.PIPE, text=True)
                with Watch() as w:
                    text, err = p.communicate()
                wall = time.perf_counter() - start
                r = json.loads(text)
                peak, user, system = map(float, err.split()[-3:])
                looked = [f for f in r["files"] if f.get("visual", {}).get("device")]
                out[f"{n} {device}"] = dict(seconds=round(wall, 1), pictures_per_second=round(n / wall, 1), recognised=len(looked), model_calls=r["batches"], cores=round((user + system) / wall, 1),
                                            largest_process_mb=round(peak / 1024), gpu_percent=round(float(np.mean(w.load))) if device == "cuda" else None)
                print(n, device, out[f"{n} {device}"], file=sys.stderr, flush=True)
    return out


if __name__ == "__main__":
    print(json.dumps(matrix() if sys.argv[1] == "matrix" else batches(*sys.argv[2:4]), indent=1))
