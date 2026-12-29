"""Measures time, memory and journal of `relate` over a folder of real files.

    python3 -P evaluation/relate/cost.py <program> <folder> [option...]

Memory is that of the program and of its parser processes, sampled from /proc.
Runs once without a journal, then twice with one, in which ids are kept.
"""

import json
import os
import subprocess
import sys
import tempfile
import threading
import time


def tree(pid):
    """Resident bytes of a process and of all its children."""
    children, size = {}, {}
    for p in os.listdir("/proc"):
        if p.isdigit():
            try:
                stat = open(f"/proc/{p}/stat").read().rsplit(")", 1)[1].split()
                size[int(p)] = int(open(f"/proc/{p}/statm").read().split()[1]) * os.sysconf("SC_PAGESIZE")
            except (OSError, IndexError):
                continue
            children.setdefault(int(stat[1]), []).append(int(p))
    own, todo, rest = size.get(pid, 0), list(children.get(pid, [])), 0
    while todo:
        p = todo.pop()
        rest += size.get(p, 0)
        todo += children.get(p, [])
    return own, rest


def run(program, folder, options):
    with tempfile.TemporaryDirectory() as d:
        report = os.path.join(d, "r.json")
        begin = time.monotonic()
        p = subprocess.Popen([program, "relate", "--quiet", "--report", report, *options, "."], cwd=folder, stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
        peak, done = [0, 0, 0], threading.Event()

        def watch():
            while not done.wait(.02):
                own, rest = tree(p.pid)
                peak[0], peak[1], peak[2] = max(peak[0], own), max(peak[1], rest), max(peak[2], own + rest)
        t = threading.Thread(target=watch)
        t.start()
        p.wait()
        took = time.monotonic() - begin
        done.set()
        t.join()
        r = json.load(open(report))
        return dict(seconds=round(took, 2), program_mb=peak[0] >> 20, parsers_mb=peak[1] >> 20, together_mb=peak[2] >> 20, report_kb=os.path.getsize(report) >> 10,
                    facts=r.get("factScan"), read=r["textScan"]["read"], reused=r["textScan"].get("reused", 0), phases_ms={k: round(v, 1) for k, v in r.get("phases", {}).items()})


if __name__ == "__main__":
    if len(sys.argv) < 3:
        sys.exit(__doc__)
    program, folder, options = os.path.abspath(sys.argv[1]), sys.argv[2], sys.argv[3:]
    new = "--versions" in options or "--references" in options
    out = dict(files=sum(len(f) for _, _, f in os.walk(folder)), megabytes=round(sum(os.path.getsize(os.path.join(d, x)) for d, _, f in os.walk(folder) for x in f) / 1e6, 1), options=options, plain=run(program, folder, options))
    with tempfile.TemporaryDirectory() as d:
        journal = ["--journal", os.path.join(d, "journal")] + (["--keep-ids", os.path.join(d, "ids.key")] if new else [])
        out["first_with_journal"] = run(program, folder, options + journal)
        out["journal_kb"] = os.path.getsize(os.path.join(d, "journal")) >> 10
        out["again"] = run(program, folder, options + journal)
    print(json.dumps(out))
