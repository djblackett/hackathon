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
| M7c export of whole parts | done, [report](m7c.md). 13,457 of 13,463 parts from held-out damaged files equal the original; the other 6 carry a note |

**Next:** nothing in this run. M7d needs a decision by the owner; the [summary](m7-summary.md) has the numbers and a proposal for M8.

## Final checks

| Check | Result |
|---|---|
| Go tests with the race detector, whole program and vision module | pass |
| `go vet` for Linux and Windows, `gofmt`, `go mod verify` | clean |
| `govulncheck`, run without installing it | no vulnerabilities |
| builds for Linux, Windows and macOS, amd64 and arm64 | pass |
| native Windows: `salvage`, `utils`, `collect`, and the recover, damage, combine and collections tests of `app` and `recovername` | pass. The other packages were only built |
| Python evaluation tests | pass |
| `analyze`, `relate`, `combine`, `collections`, `suggest`, `scan`, `images`, `ocr` against the build from before M7, 330 files | the same reports, except for times and values that also differ between two runs of the old build |
| Ctrl+C, killed parser, killed program during an export | as described in [M7c](m7c.md) |
| `go build ./...` | fails, as before M7: a research script needs `librsx.a`. No shipped program uses it |

**Tests that depend on the computer:** six tests of `relate` compare two whole reports, and a report states how much memory it may use. When Windows can promise less than about 2.5 GB, that figure changes from run to run and the tests fail. This happened once here, while other checks ran at the same time, and not again with enough memory. The code is older than M7 and was left alone. The tests should ignore the figure; that belongs into M8.

Not tested: macOS, FAT and exFAT disks, and opening the exported files in Office programs.

## Findings and mistakes

- M7a: a repeated letter table kept the parser busy for nine seconds. Work is now limited, not only size.
- M7a: an earlier version of a page counted as current when its later version was broken. Found by a test, fixed before the freeze.
- M7a: text outside the visible part of a page gave wrong names in one held-out source. Fixed after the held-out run, so the report shows both figures.
- M7b: unpacking could run on over a damaged entry and hide the next ones. Found on the development half, fixed before the freeze.
- M7b: ordinary reading takes an embedded workbook for the whole file if the outer directory is lost right behind it. Seen in the held-out half. Corrected with `--recover-damaged` only.
- M7b: ranking lines by font size gave poor names in Office files, because few paragraphs state a size. Replaced by document structure.
- Two of 259 downloads failed at first and were repeated before the held-out run.
- M7c: pictures with a zeroed hole were called complete, because only beginning and end were checked. They are `unconfirmed` now. Found on the development half.
- M7c: my first comparison of PDF pictures was wrong, not the export: `qpdf` had decoded them.
- `mutool` and LibreOffice are not installed here.
