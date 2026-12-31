"""Measures the memory of a program together with its workers.

    python3 -P evaluation/engine/memory.py program arguments...

Adds up the proportional set size of the whole process tree every 50 ms, so
that memory that processes share counts once. Linux only.
"""

import json
import subprocess
import sys
import time
from pathlib import Path


def tree(root):
    todo, out = [root], []
    while todo:
        pid = todo.pop()
        out.append(pid)
        for f in Path(f"/proc/{pid}/task").glob("*/children"):
            try:
                todo += [int(x) for x in f.read_text().split()]
            except OSError:
                pass
    return out


def pss(pid):
    try:
        for line in Path(f"/proc/{pid}/smaps_rollup").read_text().splitlines():
            if line.startswith("Pss:"):
                return int(line.split()[1]) / 1024
    except OSError:
        pass
    return 0


def main():
    begin = time.time()
    p = subprocess.Popen(sys.argv[1:], stdout=subprocess.DEVNULL, stderr=subprocess.DEVNULL)
    most, alone, count = 0, 0, 0
    while p.poll() is None:
        own, *others = (pss(x) for x in tree(p.pid))
        most, alone, count = max(most, own + sum(others)), max(alone, own), max(count, 1 + len(others))
        time.sleep(0.05)
    print(json.dumps(dict(seconds=round(time.time() - begin, 1), peak_all_mb=round(most), peak_program_mb=round(alone), most_processes=count, exit=p.returncode)))


if __name__ == "__main__":
    main()
