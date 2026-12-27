"""Write a private blinded review packet. Never emits document text to stdout."""

import hashlib
import json
import os
import sys
from pathlib import Path

from run_names import observe


def review(probe, destination, private):
    destination.mkdir(mode=0o700)
    with (destination / "names.jsonl").open("x") as sheet, (
        destination / "key.jsonl"
    ).open("x") as key:
        for row, result in observe(probe, "all", private):
            pool = result["ranked"] or []
            proposals = {
                "client": result["name"],
                "native": os.path.splitext(result["recovery"])[0],
                "rules": pool[0]["Base"] if pool else "",
            }
            options = sorted(
                set(proposals.values()),
                key=lambda name: hashlib.sha256((row["sha"] + name).encode()).digest(),
            )
            sheet.write(
                json.dumps(
                    dict(
                        id=row["id"],
                        source=row["content"] if private else row["id"],
                        identifiable=None,
                        required=[],
                        optional=[],
                        forbidden=[],
                        category=None,
                        examples=[],
                        reviewer=None,
                        names=[
                            dict(base=n, useful=None, misleading=None, notes="")
                            for n in options
                        ],
                    ),
                    ensure_ascii=False,
                )
                + "\n"
            )
            key.write(
                json.dumps(dict(id=row["id"], sha=row["sha"], methods=proposals)) + "\n"
            )


if __name__ == "__main__":
    os.umask(0o077)
    review(
        Path(sys.argv[1]).resolve(),
        Path(sys.argv[2]),
        Path(sys.argv[3]).resolve() if len(sys.argv) > 3 else None,
    )
