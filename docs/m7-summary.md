# M7: formats, limits and next steps

M7.0 to M7c are done. This page sums up what works and what should come next.

## Formats

| Format | Names (`analyze --recover-damaged`) | Whole parts (`recover`) | Doesn't work |
| --- | --- | --- | --- |
| **PDF** | from text of page 1, or a stored title that the text bears out | JPEG, JPEG 2000, embedded files, text | encrypted files; letters without a table and with codes of their own; bare pixels, fax and JBIG2 pictures |
| **DOCX, PPTX, XLSX** | title, heading, first slide, sheet names, first row | pictures, embedded files, text, inner files | encrypted files; macros are never run or read as text |
| **ODT, ODP, ODS** | the same | the same | the same |
| **ZIP** | none, as for intact ones | every entry that agrees with its checksum | LZMA, Deflate64, AES and others: listed only |
| **EPUB** | none | entries | its text is not read |
| **JPEG, PNG, WebP** | through the picture steps since M4a | – | – |
| **TIFF, MP4, old DOC/XLS/PPT, RAR, 7z, TAR** | – | – | not searched |

| Damage | PDF | ZIP-based |
| --- | --- | --- |
| end or index missing | works well | works well |
| hole in the middle | the parts beside it | the parts beside it |
| beginning missing | 19 of 90 named | 17 of 80 named |
| saved more than once | replaced text is marked and names nothing | if two versions remain and nothing decides, neither names the file |

## Held-out results

| | Files | Result |
| --- | ---: | --- |
| cut PDF files named | 180 | 142; none before |
| PDF names that contradict the document | 288 | 4 before a fix. **The target of 1 % was not shown** |
| readable Office and OpenDocument files named | 404 | 267 |
| their names that contradict the document | 273 | 0, upper bound 1.4 % |

All held-out files have been seen now. Raising any confidence needs new ones.

## Should M7d be built?

M7d would write a new container around the surviving parts. **For PDF no. For Office a small version is worth a try, after people have used M7c.**

| Held-out damaged files | A rebuilt container could help |
| --- | --- |
| Office and OpenDocument, index missing or zeroed | in all 144, every entry is whole |
| Office and OpenDocument, cut off | in 103 of 144, the parts that a program needs are whole |
| the same with a hole, or without a beginning | in 64 of 144 |
| PDF, cut off | `qpdf` already finds pages in 104 of 168 |
| PDF, index missing or zeroed | `qpdf` already finds pages in 122 of 150 |

M7c gives text and pictures of such an Office file. A rebuilt one would also give layout and tables. Whether Word opens the results wasn't tested.

If you decide for it, it should do only this:

1. Write a new file with a new index around entries that agree with their checksum. Change no entry and invent none.
2. Refuse if a needed part is missing or stands there twice with different content.
3. Call the result "rebuilt from surviving parts", list what is missing, and never treat it as the original.
4. Count as done if at least 90 % of the files with whole core parts open in LibreOffice and Word, on new files.

**M7e and other reconstruction:** not recommended. Joining two damaged copies needs real cases first, and none have been found.

## Smaller open points in M7

- Text of EPUB files, and tables beyond the first row.
- Bare-pixel pictures of a PDF as PNG. That would be a conversion and has to be called one. There are 4,167 of them in the held-out files.
- Decoding PDF pictures to find holes that aren't zeros.
- Scans without text: `recover`, then `analyze` on the new folder works, but takes two steps.

## Proposal for M8: consolidate

> Point 2 and much of point 4 were done in [M8a](m8a.md). The plan for the rest is in the [M8b proposal](m8b-proposal.md).

In this order:

1. **Try it with people and real recovered files.** All damage here was made by a script.
2. **Fix ordinary reading.** M7 found four faults: words of intact PDF files are split (`fran-ç-ais`), OpenDocument text is hardly read, large healthy workbooks are called damaged, and a presentation can get the name of a workbook inside it. The new readers do better in the first two.
3. **A tested step that applies a plan** with verified copies, as the export of M7c does.
4. **Fewer commands.** `analyze`, `collections` and `recover` cover normal use. The others could move under one heading for experts.
5. **Decide about `--recover-damaged` as a default** once the first two points are done. It doesn't touch healthy files.
6. **A release** with builds for Linux, macOS and Windows. macOS was never tested.
