"""Combine the saved bench.py sections: python3 evaluation/image/collect.py > evaluation/results/m4a.json"""

import json
from pathlib import Path

RESULTS = Path(__file__).resolve().parents[2] / ".m3-images" / "results"
SECTIONS = "environment stages codecs scaling large storage interop shipped damage".split()

if __name__ == "__main__":
    print(json.dumps({s: json.loads((RESULTS / f"{s}.json").read_text()) for s in SECTIONS}, indent=1))
