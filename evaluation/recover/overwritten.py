"""Measures how often damage inside a JPEG is noticed when nothing states a checksum.

    python3 -P evaluation/recover/overwritten.py FOLDER_WITH_JPEGS PROGRAM [COUNT]

Each picture is put into a PDF without an index, once intact and then with 512
bytes in its middle overwritten. The program is asked what it says about it.
"""

import json
import random
import subprocess
import sys
import tempfile
from collections import Counter, defaultdict
from pathlib import Path


def damages(b, r):
    at = len(b) // 2
    other = r.randrange(len(b) // 4, len(b) // 3)
    yield "intact", b
    yield "zeros", b[:at] + bytes(512) + b[at + 512:]
    yield "random bytes", b[:at] + r.randbytes(512) + b[at + 512:]
    yield "data from another place in it", b[:at] + b[other:other + 512] + b[at + 512:]
    yield "text", b[:at] + (b"The quick brown fox jumps over the lazy dog. " * 12)[:512] + b[at + 512:]
    yield "512 bytes gone", b[:at] + b[at + 512:]


def main(folder, program, count=150):
    r, seen, said = random.Random(8), set(), defaultdict(Counter)
    files = sorted(Path(folder).rglob("*.jpg"))
    r.shuffle(files)
    with tempfile.TemporaryDirectory() as tmp:
        for f in files:
            b = f.read_bytes()
            if len(b) < 8192 or b in seen or len(seen) >= int(count):
                continue
            seen.add(b)
            for how, d in damages(b, r):
                head = b"%%PDF-1.4\n4 0 obj\n<</Type/XObject/Subtype/Image/Width 1/Height 1/Filter/DCTDecode/Length %d>>\nstream\n" % len(d)
                Path(tmp, f"{len(seen):04d}-{how.replace(' ', '_')}").write_bytes(head + d + b"\nendstream\nendobj\n")
        p = subprocess.run([program, "recover", "--json", "--quiet", "--workers", "8", tmp], capture_output=True, timeout=300)
        for s in json.loads(p.stdout)["sources"]:
            how = Path(s["path"]).name[5:].replace("_", " ")
            a = [a for a in s["artifacts"] if a["kind"] == "picture"]
            zeros = a and any("zeros" in x for x in a[0].get("limits") or [])
            said[how][(a[0]["integrity"] if a else "not offered") + (", long run of zeros" if zeros else "")] += 1
    print(json.dumps(dict(pictures=len(seen), said={k: dict(v) for k, v in said.items()}), indent=1))


if __name__ == "__main__":
    main(*sys.argv[1:])
