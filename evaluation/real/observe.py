"""M2 single-document evidence probe plus separate whole-command replays."""

import json
import random
import re
import subprocess
import sys
from pathlib import Path
from corpus import ROOT, HERE, sha, save, verify
from isolate import run

sys.path.insert(0, str(HERE.parent / "names"))
from model import predict

WEIGHTS = json.loads((HERE.parent / "results/m2.json").read_text())["weights"]
CLI = {
    "client": (
        "--strategy metadata-only --disable-tika --workers 1 --dry-run --input in --output out --report result.json",
        "entries",
        "suggested_name",
    ),
    "recovername": ("scan --no-tika --out result.json in", "items", "suggestedPath"),
}


def variants(row, data):
    ext = row["format"]
    suffix = "." + ext if re.fullmatch("[a-z0-9]{1,10}", ext) else ""
    yield "nominal", suffix, data
    yield "missing", "", data
    number = int(row["id"][:8], 16)
    if number % 4 == 0:
        yield "wrong", ".pdf" if ext != "pdf" else ".txt", data
    elif number % 4 == 1:
        yield "truncated", suffix, data[: len(data) // 2]
    elif number % 4 == 2 and len(data) > 512:
        mid = len(data) // 2
        yield "damage", suffix, data[:mid] + bytes(128) + data[mid + 128 :]
    if ext in ("pdf", "html"):
        pattern = (
            rb"/Title\s*\(([^()\r\n]{16,180})\)"
            if ext == "pdf"
            else rb"(?i)<title>([^<>]{16,250})</title>"
        )
        match = re.search(pattern, data[:300000])
        if match:
            a, b = match.span(1)
            for kind, title in [("stripped", b""), ("stale", b"Draft minutes 1997")]:
                yield kind, suffix, data[:a] + title[: b - a].ljust(b - a) + data[b:]


def measure(binary, data, suffix, base):
    try:
        o = json.loads(run(binary, data, suffix, ["in/" + base + suffix], base=base))
        pool = o["ranked"] or []
        best = pool[0] if pool else {}
        logit = max(pool, key=lambda c: predict(WEIGHTS, dict(c["Features"], bias=1)), default={})
        policy = o["policy"]
        names = dict(
            client=o["name"] if o["legacyCandidates"] else "",
            native=Path(o["recovery"]).stem if o["nativeCandidates"] else "",
            rules=best.get("Base", ""),
            logit=logit.get("Base", ""),
        )
        scores = dict(
            client=o["confidence"],
            native=o["recovery_score"],
            rules=best.get("Score", 0),
            logit=predict(WEIGHTS, dict(logit["Features"], bias=1)) if logit else 0,
        )
        accept = dict(
            client=scores["client"] >= 0.75,
            native=scores["native"] >= 0.85,
            rules=policy["Action"] == "accept",
            logit=None,
        )
        return dict(
            names=names,
            scores=scores,
            accept=accept,
            policy=policy,
            pool=list(dict.fromkeys(c["Base"] for c in pool)),
            preview=(o["text"] or o["preview"] or "")[:10000],
            detected=o["format"],
            parsed=o["parsed"],
            native_ok=o["native_ok"],
        )
    except (ValueError, subprocess.TimeoutExpired):
        return dict(
            error=True,
            names=dict.fromkeys(["client", "native", "rules", "logit"], ""),
            preview="",
            pool=[],
        )


def command(binary, mode, data):
    args, key, name = CLI[mode]
    try:
        entry = json.loads(run(binary, data, args=args.split(), output="result.json"))[key][0]
        return dict(status=entry["status"], name=Path(entry.get(name, "")).stem)
    except (ValueError, subprocess.TimeoutExpired, IndexError, KeyError):
        return dict(status="worker-error", name="")


def main():
    bins = {n: (HERE.parents[1] / ".m3" / n).read_bytes() for n in ["probe", *CLI]}
    recipe = [Path(__file__), HERE / "isolate.py", HERE.parent / "names/model.py"]
    key = sha(
        b"".join(bins.values())
        + b"".join(p.read_bytes() for p in recipe)
        + json.dumps(WEIGHTS).encode()
    )
    cache = ROOT / key
    cache.mkdir(exist_ok=True)
    observations = []
    rng = random.Random(3501)
    freeze = subprocess.check_output(["git", "rev-parse", "1d9aa62"], cwd=HERE, text=True).strip()
    for row in json.loads((ROOT / "manifest.json").read_text())["files"]:
        digest = row["id"]
        opaque = "f%012x" % rng.getrandbits(48)
        data = verify(ROOT / digest, digest)
        path = cache / (digest + opaque)
        if not path.exists():
            cases = []
            for kind, suffix, copy in variants(row, data):
                base = opaque if kind == "nominal" else "000000"
                o = measure(bins["probe"], copy, suffix, base)
                o.update(base=base, kind=kind, sha=sha(copy), suffix=suffix, bytes=len(copy))
                if kind == "missing":
                    o["cli"] = {k: command(bins[k], k, data) for k in CLI}
                cases.append(o)
            save(path, cases)
        observations.append(dict(id=digest, cases=json.loads(path.read_text())))
    save(
        ROOT / "observations.json",
        dict(
            freeze=freeze,
            tools={k: sha(v) for k, v in bins.items()},
            python=sys.version,
            recipe=key,
            rows=observations,
        ),
    )


if __name__ == "__main__":
    main()
