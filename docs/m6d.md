# M6d · Names from related files

**Related files give a third of the unnamed documents a usable name, and no wrong one was found.** For pictures the gain is small, except where copies were analysed separately. Everything is a preview, and no name is approved or applied by this step.

| Held-out result | Documents | Pictures |
|---|---:|---:|
| Files, families | 543, 176 | 2,225, 205 |
| Without a name by themselves | 132 | 409 |
| **Get a name to look at** | **44** | **56** |
| it is the title, or what people saw | 24 | 13 |
| other words from the same document, or not known | 20 | 39 |
| wrong | **0** | **4** |
| Right names that a borrowed one replaced | **0** | **0** |

**What holds it back is the first analysis, not the relations.** A borrowed name is as good as the name of the file it comes from. For Word files and plain text, `analyze` often picks a phrase that isn't the title.

```sh
go run ./cmd/recovername analyze --report names.json ./recovered
go run ./cmd/recovername relate --from names.json --versions --stated --damaged --crops --report relations.json
go run ./cmd/recovername combine --from names.json --relations relations.json --report combined.json
```

`go run ./cmd/client combine …` is the same command. It reads finished reports, so OCR, recognition and comparison aren't repeated. It uses no model and no network, and renames nothing.

| Option of `combine` | Default | Meaning |
|---|---|---|
| `--from` | needed | a report of `analyze`. Give several for one collection analysed with different settings |
| `--relations` | none | a report of `relate --from`. Without it, only equal checksums count |
| `--verified-only` | off | leave out every name that rests on an uncertain relation |
| `--verify` | `size` | check that files are still there: `none`, `size`, or `checksum` for the files concerned |
| `--report`, `--json` | off | the full report as JSON. Private |
| `--all` | off | also list files for which nothing is offered, with the reasons |
| `--name-bytes`, `--ascii-names`, `--workers`, `--quiet` | | as in `analyze` |

Two options are new elsewhere: `relate --stated` adds the version or date that each document gives for itself, and `analyze --reuse-copies` opens only one of several equal files.

## What may cross

**Evidence crosses, never a file name.** Each relation has its own rule in `internal/borrow/policy.go`:

| Relation | Crosses | Offered as |
|---|---|---|
| same bytes | everything the content says | proposal |
| same pixels, unless plain or turned | what the picture shows. No stored title, date, place, camera or author | proposal |
| same words, 50 or more, no contradiction | titles and subjects from the text. A stored title only if the text confirms it and it holds no number | proposal |
| cut-off, damaged copy, fragment | title or subject | `…-possible-cut-off-copy` and so on |
| other format, version, extracted pages, picture of a document, part from the beginning | title or subject | `…-possible-copy`, `…-possible-version` … |
| saved again, same page, damaged picture | label or recognised title | `…-possible-copy` … |
| cut out of a picture | label, only if the crop itself shows the subject | `…-possible-crop` |

**Never across an uncertain relation:** numbers, dates, version words, people and organisations. A file from which `analyze` withheld sensitive details lends nothing across one.

**These lend nothing,** and the report says why:

- invoices, orders and reports that refer to each other
- one form filled in twice, a common passage, a shared number
- sidecars, previews, checksum lists, and files inside others
- two damaged files whose source isn't here
- several files that fit equally well
- pictures that differ in one place, similar pages, a second photograph
- families that contradict themselves

## How a name is decided

- **A file's own name always stays in the report,** unchanged and first.
- **A well-supported own name is never replaced.** A verified name that differs is shown beside it as a conflict. An uncertain one is rejected.
- **A plain category** such as `report` can be refined by a verified name.
- **A weakly supported source** gives an alternative at most, even over a proven relation.
- **Two counterparts with different names** are both shown, and none is preferred.
- **A version** gets its number only from what the document says itself, for example `…-revision-2`. File names, file times and other versions never give one.
- **Everything offered is marked for review.** No borrowed name can be `confirm`.

### No circles

- **One step only.** A borrowed name is never lent on. `combine` also refuses its own reports as input.
- **Equal files are one source.** Ten copies that say the same count once, and the same evidence arriving by two ways has one `origin`.
- **Repetition never raises confidence.** The report may say how many relations offer the same name, and adds that this proves nothing.

## The report

Schema `combination-1`. For each file:

| Field | Meaning |
|---|---|
| `own` | the name from `analyze` with its support and conflicts |
| `decision` | `new`, `refined`, `alternative`, `ambiguous`, `kept` or `unresolved` |
| `borrowed` | names from other files, the best first. Up to three offered and three rejected |
| `source`, `link`, `relation`, `reading`, `strength`, `verified` | where it comes from. Strengths are those of `relate`, unchanged |
| `claims`, `leftOut`, `limits` | what crossed, what didn't, and what the name can't say |
| `use`, `why`, `conflicts` | proposed, alternative or rejected, and the reason |
| `apart` | the own name with the version that the document states |
| `refused` | relations that lend nothing, up to three |

`summary` holds the totals: names before and after, conflicts, ambiguous files, refusals by kind, names that only a picture model vouches for, and work that copies didn't repeat.

**Reports must belong together.** An id stands for a path and a content. `combine` leaves out files that changed or are gone, refuses relations made by other rules, and says when `relate` was run without `--from`. The exit status is then 3.

The report holds paths and names, so it is private. It holds no text of documents beyond the parts of names, no reference numbers of related files and no signatures.

## Measured

**The rules were committed before the held-out files were made** (`f98ad6e`), and those were measured once. Afterwards the wording of the listing changed, a damaged file keeps its extension in the suggested filename, and a word such as "Finalists" is no longer cut like "final". The same reports still give the same names. The texts and pictures come from earlier milestones, where they had tested relations. They were new to these naming rules only.

- **Documents** were made from manual pages and READMEs in 14 situations: copies, other formats, wrong stored titles, cuts, fragments, several candidates, missing sources, versions, forms, orders with invoices, hostile headings and quotations.
- **Pictures** are 205 that people had described, each with a copy, lossless and lossy versions, a thumbnail, two crops, added words and a cut-off file. One lossless version carries a wrong stored title.
- **File names** were half junk, a third true titles and the rest titles of another document.

### Five ways to name, held out

| Documents | Names gained | Right | Partly | Wrong | Right names lost | Families with a wrong name |
|---|---:|---:|---:|---:|---:|---:|
| 1. each file alone (M5c) | – | | | | | |
| 2. take the file name of a related file | 57 | 37 | 0 | **20** | **52** | **93 of 158** |
| 3. verified relations only | 13 | 11 | 2 | 0 | 0 | 0 of 10 |
| 4. all relations, conflicts ignored | 44 | 24 | 20 | 0 | 0 | 0 of 36 |
| 5. complete | 44 | 24 | 20 | 0 | 0 | 0 of 36, at most 8 % |

| Pictures | Names gained | Right | Not known | Wrong | Right names lost | Families with a wrong name |
|---|---:|---:|---:|---:|---:|---:|
| 2. take the file name of a related file | 203 | 0 | 203 | 0 | **574** | 2 of 199 |
| 3. verified relations only | 0 | | | | 0 | |
| 4. all relations, conflicts ignored | 56 | 13 | 39 | 4 | **34** | 9 of 161 |
| 5. complete | 56 | 13 | 39 | 4 | 0 | 2 of 29, at most 20 % |

- "At most" is the upper end of the 95 % interval, by family. Files of one family aren't independent.
- **"Partly"** means every word is in the document, but it isn't the title.
- **Weighing conflicts made no difference for the documents,** and kept 34 right names for the pictures.

### By relation, held out

Names given to files that had none:

| Relation | Right | Partly or not known | Wrong |
|---|---:|---:|---:|
| same words | 11 | 2 | 0 |
| cut-off copy | 4 | 8 | 0 |
| damaged copy | 5 | 8 | 0 |
| fragment | 3 | 2 | 0 |
| version | 1 | 0 | 0 |
| picture saved again | 13 | 37 | 4 |
| same page | 0 | 2 | 0 |

- **The marks were true** in all 34 uncertain names of documents. No earlier version was called a cut-off copy.
- **Left open, as it should be:** all 13 cut files that fit several others, and all 26 damaged files without a source.
- **No number crossed** that the file doesn't have, and no version was inferred. The three version numbers added came from the documents themselves and were right. Three are too few to conclude anything.
- **Misleading stored title on a picture:** in 143 cases what the same pixels show was offered beside it. 98 were right, 6 wrong, 39 not known.
- **Crops:** 31 got a more specific name beside their own: 22 right, 2 wrong, 7 not known. Most crops got none, because nothing in them showed the subject.

### Copies analysed separately

Copies within one run of `analyze` share OCR and labels already, so equal bytes add nothing there. It is different when copies were analysed in another run without the picture model:

| 205 copies | Alone | With the other report |
|---|---:|---:|
| without a name | 168 | **63** |
| right | 0 | 73 |
| not known | 36 | 65 |
| wrong | 1 | 4 |

This took 0.05 s instead of another run of the model.

### Do relations cross between subjects?

To test the choice of relations alone, half of the files in the larger collections of M6c.2 and M6c.3 got made-up names, one per source. **That data has been seen before,** so this is a check and not a new result.

| Relation, second half | Names offered | From another subject | Sources affected |
|---|---:|---:|---:|
| saved again | 1,357 | 3 | 3 of 1,070, at most 0.7 % |
| damaged picture | 118 | 0 | 0 of 110 |
| same pixels | 176 | 0 | 0 of 173 |
| versions, other formats, parts, extracted pages | 140 | 0 | 0 of 124 |
| same words | 19 | 0 | 0 of 19 |

### Work saved

`--reuse-copies` finds equal files first and opens one of each. Names, evidence and reports are the same apart from times and the note that a stage was reused.

| 240 files, of these copies | Files opened | Without | With | Saved |
|---:|---:|---:|---:|---:|
| 0 % | 240 | 9.0 s | 8.8 s | 3 %, which is chance |
| 25 % | 183 | 7.4 s | 7.3 s | 2 % |
| 50 % | 125 | 5.2 s | 4.9 s | 5 % |
| 75 % | 69 | 4.1 s | 3.7 s | 10 % |
| 90 % | 33 | 3.9 s | 3.2 s | 18 % |

These are the middle of three runs with four workers, without a picture model.

**The gain is small.** OCR, labels, descriptions and naming evidence were shared between copies before. What was left is opening files and decoding pictures. The parser runs again for a copy with another extension, because it looks at the extension.

| Result of `analyze` | Shared between copies |
|---|---|
| text recognition, picture labels, checked model answers | always, since M5c |
| stored content and structure | with `--reuse-copies`, for the same extension |
| decoding and measuring a picture | with `--reuse-copies` |
| path, file times, own report entry | never |

### Time and memory

| Step, held-out half | Documents | Pictures |
|---|---:|---:|
| `analyze` | 11.1 s, 497 MB | 76.8 s, 476 MB |
| `relate` | 2.1 s, 45 MB | 18.3 s, 570 MB |
| **`combine`** | **0.05 s, 25 MB** | **0.09 s, 48 MB** |

| Made-up reports, 50,000 files | Time | Process | Report |
|---|---:|---:|---:|
| mostly unrelated | 0.3 s | 181 MB | none listed |
| pairs of equal texts | 0.7 s | 278 MB | 16 MB |
| similar pictures in tens | 0.5 s | 240 MB | 16 MB |
| one form, filled in 50,000 times | 0.4 s | 228 MB | 15 MB |
| all cut from one file | 1.7 s | 449 MB | 50 MB |
| one family of versions | 1.5 s | 406 MB | 50 MB |
| several files fit each | 0.5 s | 257 MB | 15 MB |
| copies in groups of 20, with different names | 2.7 s | 1,130 MB | 130 MB |
| 50,000 equal texts, with different names | 2.5 s | 1,050 MB | 128 MB |

With 10,000 files it takes about a fifth of that. **Many copies with contradicting names make large reports,** because each file lists what it was offered and why not.

Each file is offered at most five names per equality and asks at most eight counterparts, so work grows with the number of files. Two runs gave the same report in every case.

> **Since [M8a](m8a.md)** the two large cases need about 300 MB, and `--compact` writes 16 MB instead of 128 MB.

**The memory shown is that of the whole process.** `combine` has no limit of its own: it holds the reports it reads and the one it writes.

### Checked by tests

- **Circles and chains:** a closed ring of relations passes a name on by one step and no further.
- **Repetition:** six files with one text support a name no better than one file.
- **Contamination:** a wrong name in a family of 21 replaces none of the others.
- **Privacy:** card numbers, people, reference numbers and text from a document don't reach another file's name.
- **Changed, missing and mismatched reports** are noticed, and source files stay as they were.
- **Nothing else changed:** the output of `analyze`, `relate`, `suggest`, `images` and `scan` is the same as before this milestone, apart from times.
- **Windows:** the new tests pass there natively. macOS wasn't tested.

## Known gaps

| Gap | Effect here |
|---|---|
| Titles of Word files and plain text are often missed by `analyze` | the borrowed name is a phrase from the text, and only an alternative |
| A later edit that begins the same way looks like the whole of a cut file | the name keeps the mark `possible` and carries no version |
| Two damaged files without their source | nothing crosses |
| Similar text or pages don't settle which version it is | no number or date crosses |
| A screenshot of a version that isn't here | gets the title at most, marked `possible-picture` |
| A crop without the subject | gets nothing, also when it could have |
| Photographs from a fixed camera | can be read as saved again. 2 of 1,357 offers came from the same series |
| A small change in a text or page can go unnoticed | the names say `possible`, and limits are listed |
| Forged or repeated ids | ids never carry a name |
| A picture label that only one of two versions got | is less reliable: 4 wrong for 13 right. The model was unsure about the other version |

**Investigated and left out:** names such as `invoice-for-purchase-order` from a reference. In the corpus both documents had names of their own, and a wrong reference would connect two firms.

**Not tested:** real recovered collections, languages other than English, and whether people find the names useful. The checks of names compare words, so "right" doesn't mean that a person would choose that name.

## What this allows for M6e

- **Usable for groups:** equal bytes, pixels and words; versions; a damaged file with its only counterpart.
- **Not usable:** forms, passages, shared numbers without the same firm, similar pages.
- **Group names** should come from what members state themselves, never from borrowed names.

The proposal is in [M6e](m6e-proposal.md). [Results](../evaluation/results/m6d.json). Repeat with `python3 -P evaluation/combine/measure.py documents dev`, `pictures`, `transfer`, `copies` or `scale` and a built program.
