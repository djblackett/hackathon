# Recovery strategy

Deliverable 7. A proposal, with measured support from `findings/measurements.md`.

## Scope

This starts **after** PhotoRec, TestDisk or a similar tool has written files out. Rebuilding filesystems or carving raw disk images is a separate problem and should stay out of this project.

## Two modes

`--mode organize` (default) and `--mode recovery`. The mode changes how much each source is trusted:

| Evidence | Organise | Recovery | Why |
|---|---|---|---|
| Existing filename | High, unless it looks random | None | PhotoRec does not keep names |
| Folder name | Medium | None | `recup_dir.7` is meaningless |
| Filesystem dates | Low to medium | **None, and never in a name** | They show when recovery ran |
| Extension | Medium | Low | A hint only |
| Signature and container check | High | High | Survives |
| Embedded title | Medium, if corroborated | Medium, if corroborated | 47% wrong either way |
| Embedded dates (EXIF, office created) | High | **High** | Often the best date left |
| Embedded author, company | Low | Medium | Useful for grouping |
| Text from the first page | High | High | The main source |
| Similar files | Low | Medium | There is no folder to help |
| Recovery tool's sector number | None | Record only | Unproven, open question 6 |

## Path for each file

1. **Fingerprint.** Hash and size. Zero-length and all-zero files are reported and stop here.
2. **Identify by content.** Signature first, extension ignored. If the signature says nothing, use Magika, which kept 67% accuracy after the first 4 KiB was lost, against 24% for libmagic.
3. **Check completeness.** Record one of `intact`, `truncated`, `damaged`, `unknown`:

| Format | Quick test |
|---|---|
| PDF | `%%EOF` near the end; cross-reference table loads |
| ZIP family | End-of-directory record present |
| JPEG | Ends `FF D9`; no long grey area when decoded |
| PNG | `IEND` chunk; checksums |
| OLE | Sector table within file length |
| MP4 | `moov` atom present |
| Text | Sudden switch to binary |

4. **Parse normally**, within limits.
5. **If that fails, salvage text:**

| Format | Method | Measured |
|---|---|---|
| Truncated PDF | Inflate every stream; read text operators | Readable English from 41 of 60 with 30% lost, against 2 for PDFium |
| Truncated `.docx`, `.xlsx`, `.pptx`, `.epub`, `.odt` | Walk ZIP local headers; inflate what is there | 30 of 30 for `.docx`, synthetic |
| Legacy Office | Read streams that are whole; then scan for UTF-16 and Windows-1252 runs | Not tested |
| JPEG | Decode the readable part for OCR and hashing; read EXIF, which sits at the front | Not tested |
| Anything | Runs of printable text, checked against a word list | Not tested |

Text salvaged from a PDF needs a language check before use. Fonts with custom encodings give nonsense that looks like text, and words arrive split ("TRANSPOR T").

6. **Rank and name** as usual, with a `damaged` feature that lowers `p`.
7. **Mark it.** Add `damaged: true` to the report. Put `-partial` in the name only if the user asks.

## Metadata that misleads

Reject or lower the weight of: producer defaults; the operating system's install date (many files sharing one date); dates before 1990 or in the future; camera clocks at `2000-01-01`; author fields shared by hundreds of files; titles found on several different documents. The last three are visible only by comparing files.

## Handling untrusted files

Recovered disks contain malware, and the govdocs1 publishers say their corpus does too. Limits and isolation are in `privacy-and-security.md`. Never open, run or preview a file with its native application.

## Rules for a long run

- One bad file never stops the run.
- Every input file appears in the report exactly once, with a reason if it was not named.
- A run can be stopped and resumed from the cache.
- Originals are never modified. `--rename` is refused in recovery mode.
- Copies are verified by hash before the report says "copied".
