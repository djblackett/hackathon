# M6a · Which files belong together, and how sure that is

**The new command `relate` finds copies, files that also sit inside documents and archives, and companions such as sidecars.** For every relation it says what it rests on and how sure it is. It only reports: nothing is deleted, moved, renamed or extracted, and it needs no model and no network.

| Check | Result |
|---|---|
| 1,475 made-up files with known relations | all 50 groups of copies and all 325 proven relations found, none false |
| 200 weaker relations in the same files | all found with the expected strength; none shown as proven |
| 125 pairs that look related and aren't | none reported |
| 7,556 real files, 2.3 GB | same 563 groups and 468 embedded copies as a second, separate implementation |
| 1,897 components of 38 real documents and archives | all found, none false, by the same comparison |
| 100,000 made-up signatures | 0.08 to 1.0 s, depending on the kind of collection |

**The first two rows are a check of the program, not a forecast.** I made those files, so they contain only cases I thought of. Sidecars, checksum lists and stored names occurred only there: the real files held none that matched.

[Results](../evaluation/results/m6a.json) · [Plan for M6b](m6b-plan.md) · [Proposal for M6](m6-proposal.md) · [M5c](m5c.md)

## Try it

```sh
go run ./cmd/recovername relate ./recovered                                # copies only
go run ./cmd/recovername relate --inspect ./recovered                      # also inside documents and archives
go run ./cmd/recovername analyze --report names.json ./recovered
go run ./cmd/recovername relate --from names.json                          # copies, without opening a file
go run ./cmd/recovername relate --inspect --journal work.journal --report relations.json ./recovered
```

`go run ./cmd/client relate …` is the same command. Options go before the files.

| Flag | Meaning |
|---|---|
| `--from` | takes the checksums from a report of `analyze`; can be repeated, not combined with files |
| `--inspect` | looks inside files; needs the files themselves, also with `--from` |
| `--max-entries`, `--max-expand`, `--file-time` | limits for one file: 4,096 components, 512 MB, 30 s |
| `--budget`, `--workers` | time for the run, files in parallel |
| `--journal` | keeps what was found inside files; may be the journal of `analyze` |
| `--report`, `--json` | the full report as a new private file or on screen |
| `--digests` | adds checksums to the report |
| `--all` | lists every file of large groups |

**Exit status:** 0 complete, 1 error, 3 a valid report of an incomplete run.

**Without `--inspect`** a folder run reads only files that share their size with another one. **With `--from`** no file is opened. With both `--from` and `--inspect`, each file is read again, and one that changed since the analysis is left out and listed.

## What the strengths mean

| Strength | Rests on |
|---|---|
| `proven` | equal SHA-256, compared by the program |
| `likely` | a stored id fits exactly one content, and nothing speaks against it |
| `possible` | only a stored name fits, or something speaks against it |
| `insufficient` | several files fit equally well. The candidates are listed, and none is chosen |

| Relation | Example | Strongest possible |
|---|---|---|
| copies | the same bytes under other names, folders or extensions, or with none | `proven` |
| `holds` | a document, archive or PDF contains the bytes of another file | `proven` |
| `lists` | a checksum list names the checksum of a file | `proven` |
| `describes` | an XMP sidecar has the document id of a picture | `likely` |
| `derived-from` | a picture names the id of its source | `likely` |
| `preview-of` | a cached thumbnail states name and size of its source | `likely` |
| `mentions` | a CUE sheet or subtitle file states a file name | `possible` |

- **Only copies form groups.** If a picture is in two documents, those documents aren't therefore related. They appear under "shared" when no separate file has that picture.
- **Relations are between contents.** A relation with a copied file is written once and points to the group, so copies never multiply records.
- **Ids can be forged or copied along**, so an id alone never proves anything. Two files with one id are reported as unclear, not as versions.
- **Equal names, neighbouring paths and equal titles** relate nothing by themselves.
- **"Look at" isn't "original".** A copy group names one file to open first, the first by path whose extension suits the content. The bytes don't say which came first.
- **Two sizes for copies.** One counts every path beyond the first. The other leaves out paths that share their storage, such as hard links. A file system may still free less, for example with snapshots.
- **Empty files** are listed apart. They are all equal, and that means nothing.

## What it looks into

| Read | Not read |
|---|---|
| ZIP, TAR, GZ, TAR.GZ | 7z, RAR, XZ, Zstandard, BZIP2, CAB |
| pictures, attachments and thumbnail of DOCX, XLSX, PPTX | old Office files (DOC, XLS, PPT) and e-mail attachments |
| pictures of ODT, ODS, ODP, ODG; EPUB | |
| JPEG and JPEG 2000 pictures and attachments in PDF | PDF pictures stored as bare pixels: they never were a file |
| EXIF thumbnails | RAW previews |

One container inside another is opened, a third level isn't. A file that can't be read completely is listed as `partial`, `limited`, `damaged`, `encrypted`, `unsupported` or `failed`, with the reason. What was readable still counts.

**Hostile files:** each parser runs in a separate process that is stopped at its limits for memory and time. Entry names are never used as paths. Limits count expanded bytes, not the sizes that an archive claims. 2 million random mutations caused no crash.

## Privacy

- **The report holds paths and stored file names.** Treat it as private. `--report` creates a file that only you can read.
- **Checksums only with `--digests`.** Anyone who has the same file can recognise it by them.
- **Stored ids never appear**, not even as a hash. For comparison they are sealed with a key: a new one each run, or one kept in the journal.
- **The journal is more sensitive than the report.** It holds checksums of components and that key. A sealed id or a checksum isn't anonymous for someone who has the journal or the same file.

## Speed

| 100,000 signatures | Compare | Report | Extra memory | Relations | Report size |
|---|---:|---:|---:|---:|---:|
| mostly unique files | 0.08 s | 2 ms | 33 MB | 2,000 groups | 0.5 MB |
| many small groups | 0.09 s | 35 ms | 59 MB | 33,300 groups | 8.2 MB |
| three huge groups | 0.11 s | 12 ms | 53 MB | 3 groups | 1.7 MB |
| the same id over and over | 0.16 s | 19 ms | 86 MB | 10,000 | 2.4 MB |
| 1,000,000 components | 1.01 s | 51 ms | 305 MB | 50,000 | 9.3 MB |
| mixed | 0.21 s | 19 ms | 105 MB | 7,063 groups, 12,000 | 4.4 MB |

From 10,000 to 100,000 signatures, the time grows 10 to 19 times and the number of relations 10 times, so nothing grows with the square. The target was 10 s.

**These numbers leave out reading.** Reading and hashing is nearly all of the work with real files, and depends on the disk:

| Real files | Without `--inspect` | With `--inspect` |
|---|---:|---:|
| 7,556 files, 2.3 GB | 0.2 s, 1,936 files read | 1.4 s |
| 20,000 files of 20 KB, all of equal size | 0.5 s | 0.7 s |

All files were in the memory of the system by then. A first run on a hard disk is as slow as the disk: 2.3 GB at 150 MB/s would take about 15 s.

## A correction to names

`analyze` proposed `ignore-all-pre` with the mark `confirm` for a photo of a pizza with that text on it. The cause wasn't the phrase. The first line of any short caption counted as standing "at the top", because the page was measured by its own text, and position alone made it a title.

**Now words on a picture need more than their place to count as its title**, such as larger letters. The text is still used, with the mark `check`. Documents are unaffected, including documents about prompt injection.

Of 581 names, 11 changed, all from `confirm` to `check`. Three of those are now right (`pizza`, `boat-canal`, `sheep`), one is wrong and marked `check`, and seven can't be judged. No name known to be right was lost. This changes `suggest` and `analyze`; other commands give the same output as before.

## What was there before

| Finding | Use in M6a |
|---|---|
| `analyze` reports hold SHA-256, a stable id, size and path | `--from` reuses them |
| `analyze` marks files with the same content (`sameAs`) | kept; `relate` adds groups, sizes and storage |
| Perceptual hashes find similar pictures | left for M6b; similar is not equal |
| Disposable parsers with memory limits | reused for looking inside files |
| Readers for DOCX, PDF and archives read text and names, not embedded files | new reader in `internal/parts` |
| Metadata readers dropped XMP ids | now kept for `relate` only, never in other reports |
| Journal of finished work by content | reused, with its own keys |

```
folder or report ─► checksums ─► internal/parts ─► internal/relate ─► report
                                 (--inspect only,    (hash maps, no files,
                                  own processes)      programs or network)
```

## Limits

- **Damaged, cropped or re-saved copies aren't found.** One changed byte makes a file different. That is M6b.
- **Versions of a document aren't recognised**, even with the same stored id.
- **Ids in PDF and TIFF files aren't read**, so sidecars of those formats aren't matched.
- **An archive whose index is lost** is reported as damaged, and its entries aren't recovered.
- **Thumbnails that recovery renamed** are matched by content only. Stored name and size could point to the source, but the size alone fits too many files.
- **Real sidecars remain untested.** 33 real pictures named a source by id, and none of those sources was in the collection.
- **Two real containers were read only partly:** one had a damaged entry, the other two archives on a third level.
- **24 old Office files weren't looked into.**
- **Windows:** the tests for this milestone pass there natively. Two older tests, in `internal/plan` and `internal/tools`, fail there because they expect `/` and `printf`; that code didn't change. For macOS the code was only checked by `go vet`.
- **Times are from one computer** (i7-12700K, WSL2). Compare times are the middle of three runs, the others single runs.

## Repeat the evaluation

```sh
python3 -P evaluation/relate/measure.py controlled                        # 6 s
.m3-ocr/venv/bin/python -P evaluation/relate/measure.py real              # 10 s, needs the recordings and PDFium
python3 -P evaluation/relate/measure.py scale                             # 20 s
python3 -P evaluation/relate/measure.py reading                           # 10 s
python3 -P evaluation/relate/measure.py publish
```

`evaluation/relate/corpus` writes the made-up files and the truth about them.
