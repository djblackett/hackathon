# M7b: entries of damaged ZIP, Office and OpenDocument files

`analyze --recover-damaged` also reads DOCX, XLSX, PPTX, ODT, ODS, ODP and ZIP files whose directory is lost.

A ZIP-based file lists its entries at its end. If the end is missing, ordinary programs don't even recognise the file. But each entry also has a header of its own, and most state size and CRC-32. `internal/salvage` reads those, in a disposable process and without writing anything.

## Result

80 fresh files, not looked at before the rules were committed (`9731f01`), each damaged in up to seven ways. Python's `zipfile` read the intact originals.

| Held-out files | Files | Named before | Named now |
| --- | ---: | ---: | ---: |
| cut to 50–80 % | 80 | 1 | 51 |
| cut to 90 % | 80 | 1 | 53 |
| directory missing | 80 | 2 | 58 |
| directory overwritten with zeros | 80 | 2 | 58 |
| 5 % in the middle and the directory missing | 80 | 2 | 44 |
| first 5 % missing | 80 | 0 | 17 |
| main part stored twice, directory missing | 72 | 2 | 2, both by ordinary reading |

8 of the 80 are plain ZIP archives. They get no name, as intact ones don't either.

- **Entries:** all 14,011 undamaged ones were found with the right bounds and checksum. None was missed or given wrong bounds. 51 contradicted their checksum and were not used.
- **Format:** recognised in 530 of 552 damaged files. Over half of the rest lost their beginning.
- **Names:** 267 of 404 damaged documents with readable text (66 %). In cut files 100 of 136.
- **Quality:** of 273 names, 104 match the published title and 169 are other text of the document. **None contradicts it** (upper bound 1.4 % if files were independent; they come from 80 sources). Some are true but say little, such as `read-me`, `figure-1` or `presenter-s-name`.
- **Words:** all 234,239 recovered words are in the intact document.
- **Cost:** 7 ms per file in the median, 281 ms at most, 73 MB. No timeout.

108 of the 273 names are for files that have none when intact, mostly OpenDocument. Ordinary reading takes little text from those, so **that part is not a gain of recovery.** Ordinary reading should learn it.

## A mistake of ordinary reading

In 10 damaged held-out presentations from three sources, the directory was lost right behind an embedded workbook. Ordinary reading then finds the workbook's own directory and names the presentation after the workbook, with medium confidence. The "named before" files above are these. With `--recover-damaged` this is now noticed, and the name comes from the outer file. Without the flag it stays, because reports must not change. The correction came after the held-out run, which it doesn't affect otherwise.

## When an entry counts

| Entry | Taken as |
| --- | --- |
| size and CRC-32 agree | whole, `checksum` |
| content agrees, but the packed size is wrong | whole, with a note |
| CRC-32 or size disagrees | `mismatch`. Its text is never used |
| breaks off at the end of the file | incomplete. Text before the break is used and marked |
| checksum behind the data is missing | not confirmed, unless the directory still states it |
| not packed, without a stated size | found only if a later record fits in both size and checksum |
| two entries with one name | neither is used, unless what is left of the directory decides |
| stands inside a damaged entry | listed with a note, never used for the outer file |
| encrypted, or packed with LZMA, Deflate64 and others | listed, stays closed |

A document's names come from its structure: the stored title if the text bears it out, a heading in the first 12 paragraphs, the opening line, the title of the first slide, the names of sheets, the first row of a table. All are for review only.

## Limits

Files up to 64 MB. The limits of M7a apply to entries too, and nested archives are not opened. Names of entries are shown without control characters and never used as a path. Macros and links are not followed. EPUB files are recognised, and only their entries are listed. The first row of the first sheet is read, not whole tables. Tests cover 11 hostile archives, 4,500 randomly damaged files and wrong sizes, methods, names and checksums; 2.7 million fuzz runs found no crash.

Results: [m7b.json](../evaluation/results/m7b.json).
