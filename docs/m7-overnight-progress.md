# M7 · Progress of the overnight run

Branch `feature/m7-damaged-file-content-recovery`, from `f94e7dc`. Scope: M7.0, M7a, M7b and M7c, in this order. M7d and M7e are not part of it.

## Stop conditions

**A stage starts only when the one before it is validated, committed and pushed.** M7a comes first among the parts that are built.

| Stop | When |
|---|---|
| this stage, keep what works | its naming misses the target on held-out files. The extraction stays, and the naming is lowered or removed |
| this format | it can't be read within the limits for time, memory and expanded size. It is documented as unsupported |
| the whole run | a source file changes; ordinary analysis of healthy files changes; a failing check can't be fixed; or something needs a decision by the owner |
| new work | time or usage runs short. The smallest coherent part is finished, validated and pushed, and the rest is listed here |

Rules are fixed and committed before held-out files are measured. They aren't changed afterwards to improve a result.

## State

| Stage | State |
|---|---|
| M7.0 inventory | done, [report](m7-0.md) |
| M7a text from damaged PDFs | done, [report](m7a.md). 142 of 180 held-out cut files named. The 1 % target for contradicting names was not shown: 4 of 288, one source, cause fixed |
| M7b entries of damaged ZIP and Office files | done, [report](m7b.md). 14,011 of 14,011 intact held-out entries read, 267 of 404 readable documents named, no contradicting name |
| M7c export of whole parts | in progress |

**Next:** `recover`: a preview, then an export into a new folder with a manifest.

## Findings and mistakes

- M7a: a repeated letter table kept the parser busy for nine seconds. Work is now limited, not only size.
- M7a: an earlier version of a page counted as current when its later version was broken. Found by a test, fixed before the freeze.
- M7a: text outside the visible part of a page gave wrong names in one held-out source. Fixed after the held-out run, so the report shows both figures.
- M7b: unpacking could run on over a damaged entry and hide the next ones. Found on the development half, fixed before the freeze.
- M7b: ordinary reading takes an embedded workbook for the whole file if the outer directory is lost right behind it. Seen in the held-out half. Corrected with `--recover-damaged` only.
- M7b: ranking lines by font size gave poor names in Office files, because few paragraphs state a size. Replaced by document structure.
- Two of 259 downloads failed at first and were repeated before the held-out run.
- `govulncheck`, `mutool` and LibreOffice are not installed here.
