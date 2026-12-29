"""Checks the memory estimate for decoders on real pictures. Linux only.

    go build -o .m3-pictures/bin/decoding ./evaluation/relate/decoding
    python3 -P evaluation/relate/decoding.py dev

Takes the 60 largest pictures and 300 others of a set made by pictures.py.
"""

import json
import random
import subprocess
import sys
from concurrent.futures import ThreadPoolExecutor
from pathlib import Path

ROOT = Path(__file__).resolve().parents[2] / ".m3-pictures"


def main(which):
    rows = [x for x in json.loads((ROOT / f"{which}.json").read_text()) if x.get("size")]
    rows.sort(key=lambda x: (-x["size"][0] * x["size"][1], x["path"]))
    some = rows[:60] + random.Random(1).sample(rows[60:], 300)

    def one(x):
        p = subprocess.run([ROOT / "bin/decoding", ROOT / which / x["path"]], capture_output=True, text=True)
        f = p.stdout.split()
        return (f[0], int(f[1]) * int(f[2]) / 1e6, float(f[3]), float(f[4]), f[5]) if len(f) == 6 else None

    with ThreadPoolExecutor(4) as ex:
        got = [r for r in ex.map(one, some) if r and r[2] > 0]
    over = sorted(((r[3] - r[2], r) for r in got), reverse=True)
    print(json.dumps(dict(pictures=len(got), reserved_mb=round(sum(r[2] for r in got)), used_mb=round(sum(r[3] for r in got)), most_used_mb=max(r[3] for r in got), above_estimate=sum(d > 0 for d, _ in over), most_above_mb=round(over[0][0], 1), worst=over[:3])))


main(sys.argv[1])
