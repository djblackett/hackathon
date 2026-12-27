"""Partition before scoring. Draw by category before looking at confidence."""

from collections import defaultdict, Counter
import json
import re
from corpus import ROOT, save, sha, verify
from thumbnail import thumbnail


def groups(rows):
    parent = {}

    def find(x):
        while parent.setdefault(x, x) != x:
            parent[x] = parent[parent[x]]
            x = parent[x]
        return x

    for r in rows:
        k = r["family"]
        if k.startswith("Zenodo/"):
            k = "Zenodo/" + r["author"].casefold()
        if k in ["NapierOne/DOC", "NapierOne/DOCX"]:
            k = "NapierOne/Word"
        if k in ["NapierOne/XLS", "NapierOne/XLSX"]:
            k = "NapierOne/Excel"
        keys = [k]
        if r.get("title"):
            keys.append("title:" + re.sub(r"[\W\d_]+", "", r["title"].casefold()))
        # Merge near copies by common normalized prefix or identical body.
        body = re.sub(r"\d+", "@", " ".join(r["preview"].casefold().split()))
        if len(body) > 150:
            keys.append("body:" + sha(body[:500].encode()))
        for key in keys:
            parent[find(key)] = find(k)
        r["group"] = k
    for r in rows:
        r["group"] = find(r["group"])


def split(rows):
    groups(rows)
    # Fixed source cohorts. Keep both languages of the same catalogue together.
    for r in rows:
        k = r["group"]
        bucket = int(sha(k.encode())[:8], 16) % 10
        if k in ["NapierOne/JSON", "NapierOne/HTML"]:
            bucket = 0
        elif k in ["NapierOne/ICS", "NapierOne/XML", "NapierOne/Excel"]:
            bucket = 1
        elif not k.startswith("Zenodo/"):
            bucket = 9
        r["split"] = "dev" if bucket == 0 else "cal" if bucket == 1 else "test"


def sample(rows):
    strata = defaultdict(list)
    for r in rows:
        if r["split"] == "test":
            strata[r["category"], r["language"]].append(r)
    for group in strata.values():
        group.sort(key=lambda r: sha(("m3a:" + r["id"]).encode()))
    # Systematic interleaving keeps both the pilot and full queue proportional.
    ordered = sorted(
        [
            ((i + 0.5) / len(group), r["id"], r)
            for group in strata.values()
            for i, r in enumerate(group)
        ]
    )
    selected = [r for _, _, r in ordered[:60]]
    taken = {r["id"] for r in selected}

    def difficulty(r, focus):
        names = set(r["names"].values()) - {""}
        return (
            (
                not names
                if focus == "silent"
                else r["policy"]["Name"] == "high" if focus == "confidence" else len(names) > 1
            ),
            not names or not r["preview"],
            len(names),
            r["sha"],
        )

    extras = [r for r in rows if r["id"] not in taken and r["split"] == "test"]
    for focus in ("stale", "truncated", "damage", "silent", "confidence"):
        kind = "missing" if focus in ("silent", "confidence") else focus
        options = [r for r in extras if r["id"] not in taken and kind in r["variants"]]
        for r in sorted(
            options, key=lambda r: difficulty(r["variants"][kind], focus), reverse=True
        )[:4]:
            selected.append(dict(r, focus=focus, **r["variants"][kind]))
            taken.add(r["id"])
    for i, r in enumerate(selected):
        r["sample"] = "representative" if i < 60 else "diagnostic"
        r["batch"] = "pilot" if i < 30 else "full" if i < 60 else "diagnostic"
    return selected


def packet(r):
    names = set(r["names"].values()) - {""}
    # Include one additional shared-pool option to audit missed selections.
    extra = next((n for n in r["pool"] if n and n not in names), None)
    if extra:
        names.add(extra)
    names = sorted(names, key=lambda n: sha((r["id"] + n).encode()))
    text = r["preview"]
    image = None
    if not text.strip():
        from observe import variants

        original = verify(ROOT / r["id"], r["id"])
        data = next(v for kind, _, v in variants(r, original) if kind == r["kind"])
        if sha(data) != r["sha"]:
            raise ValueError("preview variant mismatch")
        if r["format"] == "webp":
            image = thumbnail(data)
        elif r["format"] in ("xls", "doc"):
            runs = re.findall(rb"(?:[ -~]\x00){8,}|[ -~]{10,}", data[:500000])
            text = "Binary text fragments\n" + "\n".join(
                x.replace(b"\x00", b"").decode() for x in runs[:120]
            )
    text = re.sub("[\x00-\x08\x0b-\x1f\u202a-\u202e\u2066-\u2069]", " ", text)
    return dict(
        token=sha((r["id"] + r["sha"] + json.dumps(names)).encode()),
        text=text[:10000],
        image=image,
        options=names,
        hashes=[sha(n.encode()) for n in names],
    )


def main():
    manifest = json.loads((ROOT / "manifest.json").read_text())
    observed = json.loads((ROOT / "observations.json").read_text())
    rows = []
    for ref, obs in zip(manifest["files"], observed["rows"], strict=True):
        if ref["id"] != obs["id"]:
            raise ValueError("stale observations")
        cases = {o["kind"]: o for o in obs["cases"]}
        rows.append(dict(ref, variants=cases, **cases["missing"]))
    split(rows)
    queue = sample(rows)
    blind = [packet(r) for r in queue]
    version = sha(json.dumps([observed["recipe"], blind]).encode())
    save(ROOT / "queue.json", dict(version=version, items=blind))
    save(
        ROOT / "key.json",
        dict(
            version=version, rows=[{k: v for k, v in r.items() if k != "variants"} for r in queue]
        ),
    )
    save(ROOT / "splits.json", {r["id"]: [r["group"], r["split"]] for r in rows})
    for key in ["split", "category", "language", "format"]:
        print(key, Counter(r[key] for r in rows), Counter(r[key] for r in queue[:30]))
    print("previews", sum(bool(o["text"] or o["image"]) for o in blind))


if __name__ == "__main__":
    main()
