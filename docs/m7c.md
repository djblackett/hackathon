# M7c: take whole parts out of damaged files

`recover` shows which parts of damaged PDF, ZIP, Office and OpenDocument files are still whole. On request it writes them to a new folder. It repairs nothing and never changes a source.

```bash
go run ./cmd/recovername recover damaged/                        # show only, writes nothing
go run ./cmd/recovername recover --output rescued damaged/       # write to the new folder "rescued"
go run ./cmd/client recover damaged/                             # the same command
```

| Option | Effect |
| --- | --- |
| `--output NEW` | writes. `NEW` must not exist and must lie outside the folder that is searched |
| `--kinds picture,file,text,component` | what to take. `component` means inner files of Office documents, such as `word/styles.xml`, and is off by default |
| `--every` | also searches PDF files and archives that seem healthy |
| `--all`, `--json`, `--report FILE` | every part with its notes; the full report |
| `--workers N`, `--quiet` | 1–32 parallel files; no progress |

The exit status is 0 for a complete run, 1 for an error, and 3 if something could not be searched or written.

## What you get

```
rescued/
  recover-report.json                  the whole run, with everything left out and why
  annual-report-3fa9c1d2e4b5/          one folder per damaged content
    word-media-image1.png              as it was stored
    recovered-text.txt                 derived, with marks
    manifest.json                      written last
```

The manifest gives for every file: path and SHA-256 of the source, byte range, how it was unpacked, the stored checksum it agrees with, completeness, limits and its own SHA-256. **A folder without a manifest was not finished.**

| Completeness | Meaning |
| --- | --- |
| `complete` | both ends are there, and a checksum or the structure agrees |
| `unconfirmed` | both ends are there, and nothing in the file confirms the rest |
| `partial` | something is known or likely to be missing. Text is always partial |

A checksum shows that a part is as it was stored. It doesn't show who made it, that it is the last version, or that it is safe.

**Text is no copy.** `recovered-text.txt` is made from the letters that could be read. It marks breaks, unreadable pages, assumed letters and text that was replaced later. Since a document can imitate such marks, the manifest repeats them with line numbers.

> **Changed in [M8a](m8a.md):** only a matching checksum makes a part `complete`. The two marks "both ends are there, and the structure agrees" and "decoded" are now `unconfirmed`, with an own field `integrity`. The 6 archive parts below are right: they were compared with the wrong file.

## Result

The damaged files of [M7a](m7a.md) and [M7b](m7b.md) were exported, and every part was compared with the intact original by `qpdf` or Python's `zipfile`. Those files were seen before, so this is a check and not a new estimate.

| Parts from damaged files | Written | Same as in the original |
| --- | ---: | ---: |
| ZIP, Office, OpenDocument, held-out | 12,373 | 12,367 |
| the same, development | 7,662 | 7,662 |
| PDF, held-out | 1,090 | 1,090 |
| PDF, development | 277 | 275 |

- **The 6 archive parts** belong to a workbook inside a damaged presentation. They carry a note that says so.
- **The 2 pictures** have a hole in the middle. Beginning and end were fine, so they were first called complete. Pictures with a long run of zeros are now `unconfirmed`. This also marks 13 of 1,597 held-out pictures that are right.
- **Not caught:** a JPEG in a PDF has no checksum. If its middle was overwritten with something other than zeros, it still counts as complete. Look at pictures before you rely on them.
- **Preview and export** named the same files with the same sizes in all runs. No source changed.
- **Cost:** 632 files gave 950 MB in 17 s, with 87 MB of memory. 788 PDF files took 13 s.

| Interrupted on purpose | Left behind |
| --- | --- |
| Ctrl+C | status 3. 1,125 files, all agree with their manifests, nothing unfinished |
| parser killed three times | status 3. 5 parts and 2 files reported as failed, 3,346 written and right |
| program killed | 4 unfinished folders without a manifest. 1,235 files in the others are right |

## Safety

- **Only the new folder is written.** Files appear there under their final name in one step and never replace anything. Links in the path are refused.
- **Stored names are never used as paths.** They lend letters and digits to a new name that is valid on Linux, macOS and Windows. Programs and scripts lose their extension.
- **The source is checked** by SHA-256 after the search, again in the parser, and before files appear. If it changed, nothing is written.
- **Contradicting, incomplete and encrypted parts are never written.** They are listed.
- **512 MB of disk space stay free.** If space or the parser fails, that file is reported and the others go on.
- **Nothing is opened or run.** Check exported files for harmful content yourself.

`analyze` and `collections` read a manifest beside a file and say that the file was exported and is no separate find. The note changes no name, relation or strength.

## Limits

- Files up to 64 MB, parts up to 32 MB, 256 MB per file, and 10,000 listed parts.
- PDF pictures that are bare pixels, fax or JBIG2 are listed and not written, because they are no files of their own. JPEG 2000 is written as `unconfirmed`.
- PDF pages, fonts and vector drawings are not taken out.
- The new folder needs a file system with hard links. FAT and exFAT sticks don't have them; choose another disk and copy later.
- An interrupted export isn't continued. Start again with another folder.

Results: [m7c.json](../evaluation/results/m7c.json). Method: [export.py](../evaluation/recover/export.py). Formats and next steps: [summary](m7-summary.md).
