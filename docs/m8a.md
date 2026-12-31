# M8a: one engine, and a program that is easier to trust

Written for: the owner of the project and people who work on it.

M8a adds no recognition, no model and no recovery method. It corrects known faults, gives the command line and the later desktop program one common engine, and makes large reports manageable. The structure is described in [Application architecture](application-architecture.md), the next step in the [M8b proposal](m8b-proposal.md).

## What changed for people who use it

- **More ordinary documents get a name.** Of 170 intact PDF, Office and OpenDocument files on the held-out list, 155 instead of 123 are named.
- **Healthy files are no longer called damaged** because they are large or need a missing decoder.
- **A mistyped command does nothing.** `client analyse` used to start an ordinary run, which copies files. Now it is an error with a suggestion.
- **`doctor` tells what is installed** for `analyze` and `collections`, and how much memory is free. Both programs have it.
- **`--help` begins with the workflow,** and a wrong flag gives one line instead of the whole help.
- **`combine --compact`** writes the same facts in a much smaller report if many files are copies.
- All earlier commands and flags work as before.

## Corrected faults

### Reading healthy documents

| Fault | Cause | Now |
|---|---|---|
| Words of PDF files were split (`fran-ç-ais`) | some programs write a word in several pieces, and gaps were judged by a fixed width | pieces are joined by the width of the font; fonts and forms that the library can't place are read by the reader for damaged files |
| OpenDocument files gave little text | only the first bytes were read, without structure | headings, tables and slides are read from the content |
| Large workbooks counted as damaged | a size limit was reported like a broken archive | read in part, with a note in `notRead`. Damage, a parser error, an unsupported format and a limit are told apart |
| A presentation got the name of a workbook inside it | the outer file had lost its index, the inner one hadn't | the inner file is evidence only. The name says nothing about the outer file, which stays without one |

| Intact files | Named before | Named now | PDF names that contradict the document |
|---|---:|---:|---|
| Development, 89 | 67 | 80 | the same 9 before and now, |
| Held-out, 170 | 123 | 155 | over both lists |

These files had been seen in M7, so this is a check and not a new estimate.

### Parts of damaged files

- **Only a matching checksum makes a part `complete`.** A picture that can be decoded is `unconfirmed`. In a test with 141 pictures, overwriting the middle often still gave a picture that decodes.
- **The six parts that seemed wrong in M7c are right.** They belong to a workbook inside a damaged presentation. The comparison had looked for them in the wrong place. Such parts now carry `inside`, with the name of the file around them.
- **A damaged ZIP file is not repaired,** and parts that contradict their checksum are never written, as before.

### Large reports

50,000 equal texts with different names, `combine --verify none`:

| | M7 | M8a | M8a with `--compact` |
|---|---:|---:|---:|
| Time | 2.4 s | 2.0–2.4 s | 1.7–2.4 s |
| Memory | 960–1,280 MB | 270–300 MB | 270–300 MB |
| Report | 128 MB | 128 MB, the same bytes | 16 MB |

There were two causes. The report was built three times in memory before it was written, and each file held its own copy of the same offers. Reports are now written piece by piece, and equal offers are shared. Every source is still listed.

**One more was found by the benchmark:** 100,000 equal files took `collections build` 64 s in M7, because a check from M7c walked through all copies for each copy. It takes 1 s now, and a test guards it.

## The engine

`internal/engine` can do everything that the desktop program needs up to a checked plan. `analyze` and `collections` already run on it, and their output for M7 folders is the same, line by line.

- **One private folder for each review** holds reports, decisions, plan and the state of the last job.
- **Jobs** have steps, exact numbers within a stage, warnings and a final state. `MoreToCome` says that later stages aren't counted yet. An estimate of the remaining time exists only once it rests on something.
- **There is no pause,** because models and workers can't be held reliably. Cancel and start again instead: finished work comes from the journal.
- **Cancelling never replaces reports.** All four are put in place together at the end. A program that was killed shows as `interrupted`.
- **Two programs can work in one folder.** Scans exclude each other. Decisions are read again before each change, so none is lost.
- **It can't change a source.** No function moves, renames, copies or deletes one, and a test lists every file operation that is allowed.

### Looking at large results

| 100,000 files, 26,666 collections | |
|---|---:|
| Open the folder (121 MB of reports) | 1.0 s |
| Memory for it | 156 MB |
| Slowest page, search, filter or order | 24 ms |
| One file with its evidence | 0.1 ms |

**No database is needed.** Think about one if folders with a million files become common: opening would take about ten seconds and 1.5 GB. That is an extrapolation and wasn't measured.

## Before and after

Best of three runs in turn, M7 program against M8a, on a computer with 20 threads. Memory is that of the largest process.

| Work | Time | Memory |
|---|---|---|
| Start | 0.01 → 0.01 s | 21 → 20 MB |
| Analyse 170 intact documents, with recognition | 19.8 → 21.4 s | 353 → 346 MB |
| Measure 120 pictures | 0.36 → 0.35 s | 70 → 79 MB |
| Relate 979 files by text, versions and pictures | 9.5 → 9.4 s | 263 → 263 MB |
| Combine 50,000 equal texts | 2.6 → 2.4 s | 964 → 297 MB |
| Export parts of 387 damaged Office files | 5.6 → 5.5 s | 44 → 43 MB |
| Open the review of 979 files again | 0.02 → 0.02 s | 23 → 23 MB |
| Collections of 100,000 equal files | 64 → 1 s | 447 → 373 MB |

**Slower:** intact documents take 8 % longer, because more of their content is read. Recovering from damaged PDF files needs up to 171 MB instead of 56 MB for one worker, since pictures are now decoded to check them.

How the configured limits relate to the memory of all processes is [described here](application-architecture.md#limits-and-actual-memory): a scan with 4 workers needs about 660 MB in all.

## Compared with M7

| Command | Files | Difference |
|---|---:|---|
| `relate` with all options, `images` | 330 | none |
| `collections list`, `show`, `plan`, `check` on an M7 folder | 330 | none, plan included |
| `scan`, copying program | 13 test files | none |
| copying program, `--dry-run` | 330 | 14 names: 12 OpenDocument files by their content instead of a date, one letter by its sender instead of its recipient, and one large document that failed before |
| `scan` | 330 | 16 names, the same files and 2 PDF files |
| `collections scan` | 330 and 979 | 16 and 54 names changed, 14 and 50 of them where there was none, and none lost. 9 and 40 files are no longer called damaged. One more collection, two versions of one page, and it is right |

All differences come from the corrected reading. Some passages now count as common text, because more documents can be read, so three relations between single files became entries for common text.

**One name got worse:** a PDF whose font hides the letters "rt" now gives `…bug-repo-template` instead of `…bug-report-template`, which had come from recognition. A repair was tried and dropped, because fonts mostly use the same mark for a space, and it lost a correct title elsewhere.

## Checks

| Check | Result |
|---|---|
| `go build`, `go vet`, `gofmt`, `go mod verify` | pass. `go build ./...` failed before |
| Go tests on Linux, and with the race detector | pass, no data race. One test failed once while other work used up the memory: it also compared the memory limit, which had been lowered. All findings were the same in 156 runs, and the test now compares only those |
| Go tests on Windows, run natively | pass. The tests needed `printf`, Unix separators and a fixed folder before |
| 18 outputs of the commands up to M5b (`scan`, `images`, `ocr`, `vision`, `suggest`, `escalate`, dry runs), with the real OCR and picture models | the same as those of the M5b build |
| Module `workers/vision`; Python tests of 12 evaluation folders | pass |
| staticcheck 2026.2.2 | no findings, 24 before |
| govulncheck | no known vulnerabilities |
| gosec | 163 findings, [partly read](application-architecture.md#build-and-test); not required |
| macOS | **compiled, never run** |

Results: [m8a.json](../evaluation/results/m8a.json). Methods: [compare.py](../evaluation/engine/compare.py), [scale.py](../evaluation/engine/scale.py), [memory.py](../evaluation/engine/memory.py).

## Known limits

- Rich text in shared strings of a workbook can shift later cells to a wrong place.
- A ZIP-based document with more than 4,096 entries counts as an archive, and only `sheet1.xml` is read as the first sheet.
- An Office file with an intact index and one corrupt part is marked as partly read, but `--recover-damaged` doesn't search it. `recover --every` does.
- `scan`, `suggest`, `apply` and the copying program keep their own settings and formats. They are finished and not part of the engine.
- The language and vision-language models were tested with stand-ins only in M8a. Their accuracy is that of [M5b](m5b.md) and [M5c](m5c.md); nothing in their code changed except where a picture is turned upright.
