# M7 · Proposal: more from damaged files

**Status: a proposal. Nothing here is built.** It rests on what [M4a](m4a.md), [M6b](m6b.md), [M6c.3](m6c-3.md) and [M6e](m6e.md) measured.

M7 would read what is still intact in a damaged file, and use it as evidence for a name. It would write recovered parts only on request, as new files, and never change a source.

**Recommendation:** start with PDFs that lost their end. They are the largest gap found so far, and the content is still there.

## What is known

| Finding | From |
|---|---|
| **18 of 19 cut-off PDFs get no name.** 16 of the 19 still hold complete text streams, and 9 of those also hold tables that turn their codes into letters | a count over the files of M6e |
| 9 of the 19 still hold a whole JPEG picture | the same |
| Cut JPEG, PNG, BMP and most WebP files already show their first part. TIFF doesn't | M4a |
| Damaged files are linked with their intact file in most cases: 332 of 338 with one hole, 294 of 306 fragments | M6b |
| Shared ranges of bytes are known exactly, and all 1,800 checked facts were true | M6b |
| Without the intact file, two damaged copies of one source are hard to judge. All 9 wrong readings were of this kind | M6b |
| 87 % of pictures with half of the file left are found again, 74 % with one candidate | M6c.3 |
| Damage inside compressed data changes all that follows | M6b |

Cut-off Office files are not in the corpus of M6e, so what is left in them has to be measured first. Their list of entries is at the end, and the current readers need it. The entries before the cut can be whole.

## Five things that must stay apart

| | Example | What it may claim | In M7 |
|---|---|---|---|
| **1. Read what survived** | text of a cut-off PDF | "written in the file". It says how much is missing | yes, first |
| **2. Take out a part that is whole** | a JPEG inside a cut-off PDF; an entry of a ZIP without its list | proven only if a checksum in the file confirms it. Otherwise "ends as its format says" | yes, second |
| **3. Repair the container** | a new list of entries for a ZIP; a new table for a PDF | a new file with the surviving parts. Not the original | only if 1 and 2 leave a need |
| **4. Fill gaps from an intact file** | a hole filled from the only counterpart | nothing new: the counterpart holds all of it already. It is a copy of that file, and is named so | a report only |
| **5. Make up what is missing** | painting the lost half of a picture, guessing words | nothing. **It is not recovered information** | **no** |

**Two damaged copies** can complete each other where their good ranges overlap and agree. That is the one case in which 4 gives something new. It needs the same bytes in the overlap, every range with its source, and a mark for what neither has. It should be proposed only if real cases are found.

## Plan

| Step | Result | Done when |
|---|---|---|
| **M7.0** Count | which damaged formats occur, and what is left in them, for PDF, DOCX, XLSX, ODT, ZIP, TIFF and MP4 | the counts decide what follows |
| **M7a** Text from cut-off PDFs | complete streams become text evidence, marked `partial`, for `analyze` | at least half of the PDFs like those 18 get a name for review; at most 1 % of those names contradict the document, on new held-out files |
| **M7b** ZIP and Office files without their list | entries are read from their own headers, and kept only if size and CRC-32 agree | no entry with a wrong checksum is ever used |
| **M7c** Whole parts | `recover --output NEW` writes them as new files, with a report of source, range and check | sources unchanged, nothing overwritten |
| **M7d** Repaired containers | only if M7a to M7c leave a need | a separate decision |

## Rules

- **Each value keeps its origin:** the range of bytes, and whether a checksum, a complete structure or neither confirms it.
- **Missing is said, never filled.** Text from a cut-off file ends with a mark. A count of pages comes only from what was read.
- **A partial text gives a name for review,** never a confirmed one, and can't settle the order of versions.
- **Parsers for broken files are the riskiest code here.** They run in the disposable workers that exist, with their limits for time, memory and expanded size, and are tested with random damage.
- **Recovered parts are new, private files** in a folder that you name. They are not opened, run or put beside the sources.
- **`relate`, `collections` and their strengths stay as they are.** A part taken from a file is linked to it as a part.

## Risks

- **Streams without letter tables.** 7 of the 16 PDFs have text that can't be turned into letters directly. OCR of their pictures is the only other way.
- **Old content.** A PDF or Office file can hold deleted text. What is found may not be what its last version showed, so it needs a mark.
- **Private leftovers.** The same text can be sensitive. It passes the present checks before it reaches a name.
- **Encrypted files** stay closed.

## Not part of M7

Generating missing content, carving files from disk images, repairing in place, removing passwords, and applying plans.

## After M7

M8 should consolidate instead of adding: fewer commands for normal use, a tested step that applies a plan with verified copies, a trial with people and real recovered files, and a release.
