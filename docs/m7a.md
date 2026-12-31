# M7a: text and names from damaged PDF files

`analyze --recover-damaged` also reads single parts of PDF files that are too damaged to open. Without the flag nothing changes.

```bash
go run ./cmd/recovername analyze --recover-damaged damaged/            # names for review
go run ./cmd/recovername analyze --recover-damaged --json --evidence damaged/ > report.json
```

A PDF that is cut off loses its table of objects, so ordinary readers reject the whole file. Most objects are still complete. `internal/salvage` finds them by their own marks, in a disposable process, and reads the text with the letter tables that survive.

## Result

90 fresh PDF files that were not looked at before the rules were committed (`c4daf81`), each damaged in up to eight ways. Poppler read the intact originals, and names were compared with those.

| Held-out files | Files | Named before | Named now |
| --- | ---: | ---: | ---: |
| cut to 50–80 % | 90 | 0 | 68 |
| cut to 90 % | 90 | 0 | 74 |
| index missing | 81 | 21 | 74 |
| index overwritten with zeros | 81 | 0 | 74 |
| first 5 % missing | 90 | 4 | 19 |
| 5 % in the middle overwritten | 90 | 75 | 79 |
| saved again with a new page 1, index missing | 88 | 0 | 88, all with the new title |
| saved again, new page 1 broken | 88 | 0 | 0, as intended |

**Target met:** 142 of 180 cut files get a name (79 %, 95 % interval 72–84 % if files were independent; they are pairs from 90 sources). The target was half.

**Quality of the 142 names:** 96 match the published title. 45 are other text of page 1. One contradicts the document. Text of page 1 is not always useful: three sources got the name of a journal or repository, others a table heading or part of a sentence. Two of those three get the same name when intact.

**Contradicting names:** 4 of 288 damaged files (1.4 %, upper bound 3.5 %), all from one of the 90 sources. The 1 % target was therefore **not shown**. The cause was a mistake: the text stood outside the visible part of a cropped double page. After the fix there are none (upper bound 1.3 %), but that run is no longer independent.

**Words:** 99.9 % of 816,017 recovered words are in the intact document. Two of 346 files were below 95 %, both the cropped source above.

**Historical text:** none was used for a name. **Pictures:** all 1,597 JPEG pictures that were called whole decode in a second program. **Healthy files:** the 1,309 files of M6e give the same report without the flag, and no intact file changed with it.

**Cost:** 19 ms per damaged file in the median, 152 ms at most. No timeout and no stopped parser. The program needed 187 MB; with `--evidence` for 788 files, 753 MB.

The 19 cut PDFs of M6e, none named before, now give 10 names. They were known already, so this only illustrates the gain. The other nine hold no readable text or a single line.

## What may name a file

Every such name is marked for review, has low confidence and says which object it comes from. `--propose supported` refuses all of them. A name needs current text of page 1, or a stored title. None of these can give one:

- text that a later version replaced, even if the later version is broken;
- text of a page whose place in the document is unknown;
- text outside the visible part of a page, or on a page where most letters are unreadable;
- a line that three pages repeat in the same size, such as a journal's name;
- a stored title that the surviving text doesn't bear out. Many programs store the title of a template.

Letters are `stated` when the file explains their codes. If the letter table is lost, the usual codes are tried and kept only if they give common words; such text is `assumed`. Other text is counted and left out. No word is completed.

## Not supported

| Case | What happens |
| --- | --- |
| encrypted | reported, stays closed |
| scan without text | pictures are listed. M7c can export them for a separate `analyze` run with recognition |
| letter table lost, codes of its own | counted as unreadable |
| JPEG 2000, JBIG2 and fax pictures | listed, not decoded |
| update that is lost without a trace | can't be noticed. The report says when earlier versions exist |
| larger than 64 MB | not read |

Words are sometimes split or joined where letter widths are lost. A stored title can be a journal's name, and is then used.

## Safety

One process per worker, killed after the time limit and at 384 MB. Limits: 64 MB read, 32 MB per part, 256 MB unpacked in total, ratio 300, 200,000 objects, nesting 32. Tests cover 24 hostile files, 3,000 randomly damaged ones and references in rings; two million fuzz runs found no crash. A hostile letter table that kept the parser busy for nine seconds was found this way and is now limited. Nothing in a file is executed, and no link is followed.

## Seen on the way

Ordinary PDF reading splits some words of intact files (`fran-ç-ais`, `significance-o-f-critical`), which the new reader doesn't. M7a leaves ordinary reading alone; the fix belongs into a later consolidation.

Results: [m7a.json](../evaluation/results/m7a.json). Method: [measure.py](../evaluation/recover/measure.py), [corpus.py](../evaluation/recover/corpus.py).
