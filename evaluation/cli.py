"""Cold Linux command timings on the same complete extensionless set."""

import json
import os
import subprocess
import sys
import tempfile
import time
from pathlib import Path
from run import cases


def observe(binary, mode):
    with tempfile.TemporaryDirectory() as folder:
        base = Path(folder)
        inputs = base / "inputs"
        inputs.mkdir()
        for index, row in enumerate(cases()):
            (inputs / f"file{index:08}").write_bytes(row[3])
        result = base / "results.json"
        if mode == "client":
            args = [
                "--strategy",
                "metadata-only",
                "--disable-tika",
                "--dry-run",
                "--input",
                str(inputs),
                "--output",
                str(base / "out"),
                "--report",
                str(result),
            ]
        else:
            args = ["scan", "--no-tika", "--out", str(result), str(inputs)]
        start = time.monotonic()
        with subprocess.Popen(
            ["/usr/bin/timeout", "-k", "1", "90", str(Path(binary).resolve()), *args],
            cwd=base,
            env={"PATH": str(base)},
            stdout=subprocess.DEVNULL,
            stderr=subprocess.DEVNULL,
        ) as p:
            _, status, usage = os.wait4(p.pid, 0)
            p.returncode = os.waitstatus_to_exitcode(status)
        elapsed = (time.monotonic() - start) * 1000
        plan = json.loads(result.read_text())
        rows = plan.get("entries", plan.get("items", []))
        counts = {}
        for entry in rows:
            key = entry["status"]
            counts[key] = counts.get(key, 0) + 1
        if len(rows) != 53:
            raise ValueError("missing reports")
        return dict(
            exit=p.returncode,
            ms=round(elapsed, 2),
            rss_kib=usage.ru_maxrss,
            counts=counts,
        )


if __name__ == "__main__":
    if len(sys.argv) != 3:
        sys.exit("usage: cli.py M0-prefix M1-prefix")
    runs = {"m0": {}, "m1": {}}
    for _ in range(3):
        for engine, prefix in zip(runs, sys.argv[1:]):
            for mode in ("client", "recovery"):
                runs[engine].setdefault(mode, []).append(
                    observe(prefix + "-" + mode, mode)
                )
    print(json.dumps(runs))
