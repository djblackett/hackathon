# Recommendations, with the eight points for each

Order is by value against effort. "Low-hanging" marks changes that cut LLM calls or bad names with no heavy dependency.

Difficulty: S is under a day, M a few days, L one to three weeks, for one person using coding agents. These are judgements.

## R1. Stop losing files: failures, renames, silence

Make extraction errors per-file; use the collision-free path in `--rename`; list every input in the report; drain errors while running.

| | |
|---|---|
| Evidence | Measured: 2 of 980 files handled before exit; 3 files renamed to 1; 25% to 31% of files never mentioned; hang after 100 failures |
| Benefit | Makes recovery runs possible, and `--rename` safe |
| Difficulty | S |
| Compute | None |
| Privacy | None |
| Dependencies | None |
| Uncertainty | None of substance |
| Validate | The probes in `evidence/scripts/bugs.sh` become tests |

## R2. Do not call an LLM with nothing to say. **Low-hanging**

Require 8 or more content words, not counting format, size and path. Never send an image's dimensions to a text model.

| | |
|---|---|
| Evidence | Measured: 163 of 477 LLM-bound files in two slices are images with only format and size |
| Benefit | About a third of calls removed, and as many invented names |
| Difficulty | S |
| Compute | Saves it |
| Privacy | Less sent |
| Dependencies | None |
| Uncertainty | The best cut-off |
| Validate | Count calls; rate names from blocked calls on 50 files |

## R3. Replace the PDF reader. **Low-hanging**

Try the newer `ledongthuc/pdf` first. Then PDFium through `go-pdfium` in WebAssembly mode, reading three pages with font sizes.

| | |
|---|---|
| Evidence | Measured: PDFium reads 479 of 484, the app names 251; 144 LLM-bound PDFs have readable text |
| Benefit | About 30% of LLM calls gain real text or are not needed; font size feeds R6 |
| Difficulty | M |
| Compute | About 7 ms per PDF native; perhaps double in WebAssembly |
| Privacy | Local |
| Dependencies | One Go module, no cgo |
| Uncertainty | The Go wrapper was not run; binary size; memory per worker |
| Validate | Rerun the 484 PDFs; over 97% readable, none over 5 s |

## R4. Read legacy Office and let Tika through. **Low-hanging**

Read `.doc`, `.xls` and `.ppt` titles and simple text; consult Tika **before** the type filter.

| | |
|---|---|
| Evidence | Measured: 259 of 259 opened; first PowerPoint title good 67%; Tika asked 0 times by default |
| Benefit | Covers most of the files skipped today |
| Difficulty | S for titles and the Tika fix, M for text |
| Compute | About 4 ms per file in Python |
| Privacy | Local. A remote Tika receives whole files |
| Dependencies | `mscfb`, `msoleps`, pure Go |
| Uncertainty | How many old files a user has; Word's text format is awkward |
| Validate | Coverage on the two slices; ranker score on `.doc` and `.ppt` |

## R5. Fix type detection. **Low-hanging**

Use a signature library; cut the sample at a character boundary; decode UTF-16 and Windows-1252; stop requiring valid JSON in 8 KiB; tighten the CSV test.

| | |
|---|---|
| Evidence | Measured: 61% against 97% for libmagic; six probes failed |
| Benefit | Audio, video, WebP, TIFF and older text files become visible |
| Difficulty | S to M |
| Compute | Under 1 ms |
| Privacy | Local |
| Dependencies | `mimetype` |
| Uncertainty | Its accuracy was not measured here |
| Validate | 968-file test, 95% or better |

## R6. Rank candidates instead of trusting labels. **Low-hanging**

Collect title candidates from every source and choose with a small logistic model.

| | |
|---|---|
| Evidence | Measured: 51% against 23%, p < 0.000001. Demonstrated: Hu et al. on Office files |
| Benefit | About twice as many good names. The largest quality gain available without a model runtime |
| Difficulty | M |
| Compute | Under 10 ms per file |
| Privacy | Local |
| Dependencies | None. Best after R3 to R5 |
| Uncertainty | 120 labels, written by an LLM, government documents, English |
| Validate | Human relabel, then a new slice; keep the current rule for HTML |

## R7. Make confidence mean something. **Low-hanging**

First lower `pdf-first-text`, `text-summary` and `first-meaningful-line` below the threshold. Then replace the score with a calibrated probability. Never set 1 after an LLM.

| | |
|---|---|
| Evidence | Measured: accepted names 45% good; 0.75 to 0.83 band 19% good |
| Benefit | Wrong names go to review instead of into the output folder |
| Difficulty | S for the first step, M for calibration |
| Compute | None |
| Privacy | **The first step alone sends more files to the LLM.** Do R2 and R6 first, or pair it with review |
| Dependencies | R6 and labels |
| Uncertainty | Above 0.8 the pilot model was overconfident too |
| Validate | Calibration error under 0.1 and risk-coverage on held-out files |

## R8. Check embedded titles against the page. **Low-hanging**

Reject known junk, and require the title's words in the first pages.

| | |
|---|---|
| Evidence | Measured: 28 of 60 wrong. Demonstrated: 26.5% right in a 2006 study |
| Benefit | Removes confident nonsense such as `microsoft-word-48428` |
| Difficulty | S |
| Compute | None |
| Privacy | None |
| Dependencies | None |
| Uncertainty | A correct title may be absent from the text; keep it as a candidate |
| Validate | Precision of accepted titles on 200 files |

## R9. Keep all scripts

Unicode word splitting and safe characters, with an ASCII option.

| | |
|---|---|
| Evidence | Measured: French broken; Greek and Chinese unidentified |
| Benefit | Usable outside English |
| Difficulty | S to M |
| Compute | None |
| Privacy | None |
| Dependencies | Optional `lingua-go` |
| Uncertainty | Chinese and Japanese need another way to split words; older tools dislike such names |
| Validate | 100 multilingual files |

## R10. Optional OCR worker

A separate program, called only when text is missing.

| | |
|---|---|
| Evidence | Measured: words in 41 of 113 images, about 30 subject captions, 0.43 s each |
| Benefit | Turns empty image prompts into names; opens scans |
| Difficulty | L |
| Compute | High by local standards: 1,000 images take about 7 minutes at four threads |
| Privacy | Local, if models are pinned and offline |
| Dependencies | ONNX Runtime, cgo or a bundled runtime, 32 MB of models |
| Uncertainty | Gain on personal photos; installation on Windows |
| Validate | 250-image set; good names per second spent |

## R11. Look at the collection

Exact copies, near copies, repeated lines, image groups. No spreading of names yet.

| | |
|---|---|
| Evidence | Measured: 23 near copies in 838; nine files with one template label; about 13 same-picture pairs in 113 |
| Benefit | Fewer calls for copies, consistent versions, boilerplate removed |
| Difficulty | M |
| Compute | About 18 ms per document in Python, less in Go |
| Privacy | A local index of the user's files |
| Dependencies | None needed |
| Uncertainty | Small effect on ranking here (51% against 49%) |
| Validate | Made duplicate and version families |

## R12. Privacy profiles, enforced

`local` by default, one network gate, a field allow-list, a visible count.

| | |
|---|---|
| Evidence | Measured: folder path, GPS, owner and serial number reach the prompt. By design: default settings use a public relay |
| Benefit | The project's main promise becomes checkable |
| Difficulty | M |
| Compute | None |
| Privacy | The point |
| Dependencies | Optional `go-landlock` |
| Uncertainty | Weaker isolation on Windows and macOS |
| Validate | Planted markers; the suite passes with no network |

## R13. Salvage damaged files

| | |
|---|---|
| Evidence | Measured: 41 of 60 truncated PDFs and 30 of 30 `.docx` give text where the app gives none |
| Benefit | Large for real recovery, none for tidy folders |
| Difficulty | M |
| Compute | Milliseconds |
| Privacy | Local |
| Dependencies | None; standard library |
| Uncertainty | How common truncation is on a real disk; font encodings |
| Validate | Damage suite, plus Dave's own recovered files |

## R14. Replace the dead cloud defaults

| | |
|---|---|
| Evidence | OpenAI's page lists the default model as shut down on 23 October 2026, and the last allowed one for 14 January 2027 |
| Benefit | The fallback works again |
| Difficulty | S |
| Compute | None |
| Privacy | Good moment to add R12 |
| Dependencies | None |
| Uncertainty | Not tested against the live service |
| Validate | One call on a public document. Fail clearly if no model is set |

## R15. Do not add Rust yet

| | |
|---|---|
| Evidence | Measured: equal speed on one routine; boundary cost under 1% of a PDF parse |
| Benefit | Avoids a second toolchain |
| Difficulty | None now; L for the full experiment |
| Compute | Neutral |
| Privacy | Neutral |
| Dependencies | None |
| Uncertainty | One small routine; Xberg not evaluated |
| Validate | `go-rust-experiment.md`, only if E3's question becomes real |

## What this could do to LLM calls

Of the 246 files that `auto` would send in slice 000 today, R2 removes 113 and R3 gives real text to 56. That is 169, or **69%**. In slice 001 it is 138 of 231, or 60%.

Do not promise "69% fewer calls". R4 brings in hundreds of files that are skipped today, and R7 sends honest low scores onward. The right target is fewer calls **per good name**.
