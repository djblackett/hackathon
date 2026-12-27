"""Compare the Go and Rust analysers. Run one section at a time, on an idle machine.

    python3 evaluation/image/bench.py SECTION > .m3-images/results/SECTION.json

Sections: environment, stages, codecs, scaling, large, storage, interop, damage, shipped.
Timed sections take half a minute to three minutes each. They run in sequence on purpose:
running them together would make them measure each other. Implementations
alternate within every repetition and the starting order rotates.
"""

import json
import os
import platform
import random
import subprocess
import sys
import time
from collections import defaultdict
from pathlib import Path
from statistics import median

HERE = Path(__file__).resolve().parent
ROOT = HERE.parents[1] / ".m3-images"
BIN = ROOT / "bin"
GO, GO3, RUST, RUST3, COUNT = (str(BIN / n) for n in ("gobench", "gobench-v3", "imgx", "imgx-v3", "imgx-count"))
MANIFEST = json.loads((ROOT / "manifest.json").read_text())


def files(*kinds, **match):
    return [
        str(ROOT / m["path"]) for m in MANIFEST
        if m["kind"] in kinds and m.get("intact", True) and all(m.get(k) == v for k, v in match.items())
    ]


def run(args, paths=None, env=None):
    """Returns parsed JSON lines with wall time, CPU time and peak memory."""
    start = time.perf_counter()
    p = subprocess.Popen(args, stdin=subprocess.PIPE, stdout=subprocess.PIPE, stderr=subprocess.PIPE, env={**os.environ, **(env or {})})
    if paths is not None:
        p.stdin.write("\n".join(paths).encode())
    p.stdin.close()
    out = p.stdout.read()
    err = p.stderr.read()
    _, status, use = os.wait4(p.pid, 0)
    wall = time.perf_counter() - start
    p.returncode = os.waitstatus_to_exitcode(status)
    if p.returncode:
        raise RuntimeError(f"{args[:3]} failed: {err[-300:]!r}")
    return [json.loads(l) for l in out.splitlines()], dict(
        process_s=round(wall, 4), cpu_s=round(use.ru_utime + use.ru_stime, 3), rss_mb=round(use.ru_maxrss / 1024, 1)
    )


def summary(values, digits=2):
    values = sorted(values)
    return dict(median=round(median(values), digits), low=round(values[0], digits), high=round(values[-1], digits), n=len(values))


def rotate(items, i):
    items = list(items)
    return items[i % len(items):] + items[: i % len(items)]


def environment():
    sh = lambda c: subprocess.run(c, shell=True, capture_output=True, text=True).stdout.strip()
    return dict(
        cpu=sh("lscpu | sed -n 's/^Model name: *//p'"), logical_cpus=os.cpu_count(), flags_avx2="avx2" in sh("cat /proc/cpuinfo"),
        note="WSL2 guest. The hypervisor hides which cores are performance or efficiency cores, and clocks are not fixed.",
        memory_gb=round(os.sysconf("SC_PAGE_SIZE") * os.sysconf("SC_PHYS_PAGES") / 2**30, 1), kernel=platform.release(), distribution=sh(". /etc/os-release; echo $PRETTY_NAME"),
        go=sh("go version"), rust=sh("rustc --version"), load_average=os.getloadavg(),
        go_modules=sh(f"cd {HERE.parents[1]} && go list -m golang.org/x/image"),
        rust_crates=sh(f"cd {HERE}/rust && cargo tree --offline -e normal --depth 1 --prefix none").splitlines()[1:],
        rust_dependency_count=len({l.removesuffix(" (*)") for l in sh(f"cd {HERE}/rust && cargo tree --offline -e normal --prefix none").splitlines()}) - 1,
        builds=dict(
            gobench="CGO_ENABLED=0 go build -trimpath -ldflags='-s -w'", gobench_v3="same with GOAMD64=v3",
            imgx="cargo build --release: opt-level 3, fat LTO, one codegen unit, stripped", imgx_v3="same with -C target-cpu=x86-64-v3",
        ),
        binary_mb={Path(p).name: round(os.path.getsize(p) / 1e6, 2) for p in (GO, GO3, RUST, RUST3)},
    )


def stages():
    """A. The same integer algorithms on the same decoded pixels."""
    picks = files("highres")[:2] + files("web")[:3] + files("screenshot")[:2] + files("scan")[:2] + files("transparent")[:2] + files("icon")[4:5]
    raw = []
    (ROOT / "raw").mkdir(exist_ok=True)
    for i, p in enumerate(picks):
        raw.append(str(ROOT / "raw" / f"{i:02}.rgba"))
        subprocess.run([GO, "raw", p, raw[-1]], check=True)
    builds = dict(go=GO, go_v3=GO3, rust=RUST, rust_v3=RUST3)
    times, results = defaultdict(lambda: defaultdict(list)), defaultdict(dict)
    for rep in range(5):
        for name in rotate(builds, rep):
            for row in run([builds[name], "stages", "7", *raw], env=dict(GOMAXPROCS="1"))[0]:
                results[row["path"]][name] = row["result"]
                for stage, ns in row["ns"].items():
                    times[stage][name, row["path"]].append(ns / 1000)
    out = {}
    for stage, t in times.items():
        per = {b: [median(t[b, p]) for p in raw] for b in builds}
        out[stage] = {b: round(sum(v), 1) for b, v in per.items()}
        ratios = [a / b for a, b in zip(per["go"], per["rust"])]
        out[stage]["go_over_rust"] = summary(ratios)
        out[stage]["go_v3_over_rust_v3"] = summary([a / b for a, b in zip(per["go_v3"], per["rust_v3"])])
    return dict(
        images=len(raw), unit="microseconds summed over the images", stages=out,
        identical_results=all(r == next(iter(v.values())) for v in results.values() for r in v.values()),
    )


def codecs():
    """B. Each ecosystem's own decoder and resizer, one thread."""
    sets = {
        "jpeg web": [p for p in files("web") if p.endswith(".jpg")][10:90:10], "jpeg 12 MP": files("highres")[:4], "jpeg progressive 12 MP": files("highres")[9:12],
        "png web": [p for p in files("web") if p.endswith(".png")][5:85:10], "png screenshot": files("screenshot")[:5],
        "webp lossy": files("web")[:8], "webp lossless": [p for p in files("transparent") if p.endswith(".webp")][::2][:3] or files("transparent")[1:2],
        "gif": [p for p in files("web") if p.endswith(".gif")][5:85:10], "tiff scan": files("scan")[4:20:5], "jpeg gray scan": files("scan")[:4],
    }
    out = {}
    for name, paths in sets.items():
        t, seen = defaultdict(list), defaultdict(dict)
        for rep in range(3):
            for impl, binary in rotate(dict(go=GO, rust=RUST).items(), rep):
                for row in run([binary, "decode", "2" if "12 MP" in name else "3", *paths], env=dict(GOMAXPROCS="1"))[0]:
                    if row.get("error"):
                        continue
                    seen[row["path"]][impl] = row
                    for k, ns in row["ns"].items():
                        t[impl, k, row["path"]].append(ns / 1e6)
        total = lambda impl, k: round(sum(median(t[impl, k, p]) for p in paths if (impl, k, p) in t) / len(paths), 3)
        both = [v for v in seen.values() if len(v) == 2]
        dist = [(int(v["go"]["result"].get("phash", "0"), 16) ^ int(v["rust"]["result"].get("phash", "0"), 16)).bit_count() for v in both]
        simd = [(int(v["rust"]["simd"].get("phash", "0"), 16) ^ int(v["rust"]["result"].get("phash", "0"), 16)).bit_count() for v in both]
        out[name] = dict(
            files=len(paths), decoded=dict(go=sum("go" in v for v in seen.values()), rust=sum("rust" in v for v in seen.values())),
            mean_ms=dict(
                go_decode=total("go", "decode"), rust_decode=total("rust", "decode"), go_analyse=total("go", "analyse"), rust_analyse=total("rust", "analyse"),
                go_full_report=total("go", "full_report"), go_resize=total("go", "resize_same"), go_resize_xdraw=total("go", "resize_draw"),
                rust_resize=total("rust", "resize_same"), rust_resize_simd=total("rust", "resize_simd"),
            ),
            output=dict(
                identical=sum(v["go"]["result"] == v["rust"]["result"] for v in both),
                phash_bits_apart_max=max(dist, default=None), phash_bits_apart_simd_max=max(simd, default=None),
                brightness_gap_max=round(max((abs(v["go"]["result"]["brightness"] - v["rust"]["result"]["brightness"]) for v in both), default=0), 3),
                sharpness_ratio_max=round(max((max(a, b) / max(1e-9, min(a, b)) for a, b in ((v["go"]["result"]["sharpness"], v["rust"]["result"]["sharpness"]) for v in both) if min(a, b) > 0), default=1), 3),
            ),
        )
    return out


def mixed():
    """Ordinary files in every format, with 12 MP photographs at about 3%."""
    paths = files("web", "screenshot", "scan", "page", "icon", "transparent") + files("highres")
    paths = [p for p in paths if not p.endswith(".ico")]  # one library refuses some icons
    random.Random(7).shuffle(paths)
    return paths


IMPLS = dict(go=[GO, "pixels"], rust=[RUST, "exact"], rust_simd=[RUST, "simd"])


def batch(impl, jobs, count, where, paths, env=None):
    binary, mode = IMPLS[impl]
    rows, use = run([binary, "batch", str(jobs), str(count), where, mode], paths, env)
    return {**rows[0], **use}


def collect(runs):
    keep = ("wall_s", "median_us", "p95_us", "cpu_s", "rss_mb", "process_s")
    out = {k: summary([r[k] for r in runs], 3) for k in keep}
    n = runs[0]["images"]
    out.update(images=n, errors=runs[0]["errors"], images_per_s=round(n / out["wall_s"]["median"], 1), cpu_ms_per_image=round(1000 * out["cpu_s"]["median"] / n, 3))
    return out


def scaling():
    """End to end from a warm page cache, 1 to 20 threads, then larger batches."""
    paths, out = mixed(), {}
    for jobs, count, reps in ((1, 412, 3), (2, 412, 3), (4, 1000, 3), (8, 1000, 3), (12, 1000, 3), (20, 1000, 3), (8, 100, 5)):
        runs = defaultdict(list)
        for rep in range(reps):
            for impl in rotate(IMPLS, rep):
                runs[impl].append(batch(impl, jobs, count, "disk", paths))
        out[f"{jobs} threads, {count} images"] = {i: collect(r) for i, r in runs.items()}
    return dict(distinct_files=len(paths), note="Counts above the distinct total repeat files, for throughput only.", runs=out)


def large():
    """10,000 images, memory limits, large pictures and allocation counts."""
    paths, out = mixed(), {}
    runs = defaultdict(list)
    for rep in range(2):
        for impl in rotate(IMPLS, rep):
            runs[impl].append(batch(impl, 16, 10000, "disk", paths))
    out["16 threads, 10000 images"] = {i: collect(r) for i, r in runs.items()}
    for name, env in (("default", {}), ("GOMEMLIMIT=256MiB", dict(GOMEMLIMIT="256MiB")), ("GOGC=25", dict(GOGC="25"))):
        out[f"go memory, 8 threads, {name}"] = collect([batch("go", 8, 1000, "disk", paths, env) for _ in range(2)])
    for jobs in (1, 4):
        runs = defaultdict(list)
        for rep in range(3):
            for impl in rotate(IMPLS, rep):
                runs[impl].append(batch(impl, jobs, 12, "disk", files("large")[:3] + files("large")[4:5]))
        out[f"large JPEG only (24-48 MP), {jobs} threads, 12 images"] = {i: collect(r) for i, r in runs.items()}
    counted = {}
    for impl, binary, mode in (("go", GO, "pixels"), ("rust", COUNT, "exact")):
        row = run([binary, "batch", "1", "412", "memory", mode], paths)[0][0]
        counted[impl] = dict(allocations_per_image=round(row["allocs"] / 412, 1), megabytes_per_image=round(row["alloc_bytes"] / 412 / 1e6, 2))
    out["allocation, 412 images"] = counted
    return out


def forget(paths):
    """Drops clean pages of these files from the page cache."""
    for p in paths:
        fd = os.open(p, os.O_RDONLY)
        os.posix_fadvise(fd, 0, 0, os.POSIX_FADV_DONTNEED)
        os.close(fd)


def storage():
    """Cold cache, warm cache and preloaded memory, plus cold and warm start."""
    paths, out = mixed(), {}
    os.sync()
    for label, where in (("cold page cache", "disk"), ("warm page cache", "disk"), ("already in memory", "memory")):
        runs = defaultdict(list)
        for rep in range(4):
            for impl in rotate(("go", "rust"), rep):
                (forget if label.startswith("cold") else lambda p: [Path(x).read_bytes() for x in p])(paths)
                runs[impl].append(batch(impl, 8, len(paths), where, paths))
        out[label] = {i: collect(r) for i, r in runs.items()}
    one = files("web")[:1]
    for impl in ("go", "rust"):
        cold = [run([IMPLS[impl][0], "analyze", *one])[1]["process_s"] * 1000 for _ in range(30)]
        warm = [run([IMPLS[impl][0], "batch", "1", "30", "memory", IMPLS[impl][1]], one)[0][0] for _ in range(3)]
        out[f"{impl} start"] = dict(
            new_process_ms=summary(cold), first_image_ms=summary([w["first_us"] / 1000 for w in warm]), later_image_ms=summary([w["median_us"] / 1000 for w in warm])
        )
    return out


def interop():
    picks = files("icon")[:1] + files("web")[:1] + files("highres")[:1]
    rows, _ = run([str(BIN / "interop"), RUST, GO, "40", *picks])
    r = rows[0]
    r["single file"] = {Path(k).name: v for k, v in r["single file"].items()}
    return r


def damage():
    """Outcomes on damaged and hostile files. Rust panics are caught and counted."""
    out = defaultdict(lambda: defaultdict(int))
    panics = []
    broken = [m for m in MANIFEST if m["kind"] in ("damaged", "hostile")]
    paths = [str(ROOT / m["path"]) for m in broken]
    peak = {}
    for impl, binary in (("go", GO), ("rust", RUST)):
        rows, use = run([binary, "analyze", *paths])
        peak[impl] = use
        for m, row in zip(broken, rows, strict=True):
            kind = m.get("format", "hostile") + " " + m.get("damage", "")
            out[kind.strip()][impl + (" error" if "error" in row else " decoded")] += 1
            if row.get("error") == "panic":
                panics.append(m["path"])
    return dict(files=len(paths), outcomes=out, rust_panics_caught=panics, process=peak,
                note="Neither binary attempts recovery here. The Go application recovers separately.")


def shipped():
    """The released command and its isolated workers, against bare engines on the same files."""
    paths, out = mixed(), {}
    for jobs in (1, 4, 8):
        runs = defaultdict(list)
        for rep in range(3):
            for impl in rotate(("command", "go", "rust"), rep):
                if impl == "command":
                    start = time.perf_counter()
                    p = subprocess.Popen([str(BIN / "recovername"), "images", "--json", "--workers", str(jobs), *paths], stdout=subprocess.PIPE)
                    p.stdout.read()
                    _, status, use = os.wait4(p.pid, 0)
                    p.returncode = os.waitstatus_to_exitcode(status)
                    runs[impl].append((time.perf_counter() - start, use.ru_utime + use.ru_stime))
                else:
                    r = batch(impl, jobs, len(paths), "disk", paths)
                    runs[impl].append((r["process_s"], r["cpu_s"]))
        out[f"{jobs} workers"] = {i: dict(total_s=summary([a for a, _ in r], 3), cpu_s=summary([b for _, b in r], 3)) for i, r in runs.items()}
    return dict(files=len(paths), runs=out, note="The command also hashes files, reads metadata, classifies and groups near duplicates. The bare engines only decode and measure, with threads instead of isolated processes.")


if __name__ == "__main__":
    print(json.dumps(globals()[sys.argv[1]](), indent=1))
