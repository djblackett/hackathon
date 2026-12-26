# Roadmap

Deliverable 10. R-numbers refer to `recommendations.md`. Each milestone ships on its own. Sizes are judgements, not promises.

```text
M0 safety ──> M1 see every file ──> M2 rank and calibrate ──> M4 OCR
   │                 │                      │
   └── M0b eval set ─┴──────────────────────┴──> M5 LLM comparison
                     M3 privacy (any time after M0)
                                            M6 collection, salvage
```

## M0. Nothing is lost (R1, R14, first step of R8). Size S

Tasks for a coding agent:

1. `WalkInfo`: turn an extraction error into an `ExtractedFileInfo` with a warning; recover from panics; add a per-file timeout.
2. Rename branch: use `destPath`, which is already computed. Refuse to overwrite.
3. Report every input, with status `named`, `unidentified`, `unsupported` or `failed`.
4. Read `errChan` in its own goroutine. Bound the workers.
5. Check the HTTP status in the Ollama and server clients; reject an empty name.
6. Require a model to be set for cloud use.
7. Correct `CLAUDE.md` (tests exist) and add the LICENSE file.

**Accept when:** the 980-file slice completes; report entries equal input files; three same-named files survive `--rename`; 1,000 failing LLM calls finish; no hidden or empty names.

## M0b. Evaluation set (deliverable 8). Size M, alongside

Relabel the 120 by hand; add 180 more, including 50 of your own files kept private; add `cmd/eval`.

**Accept when:** one command prints systems A and B with intervals, and kappa between two people is 0.6 or more on 50 files.

## M1. See every file (R3, R4, R5). Size M

Order: type detection, the Tika gate, PDF reader, legacy Office titles, legacy text.

**Accept when:** type family at least 95% on 968 files; readable text from at least 97% of 484 PDFs, none over 5 s; under 5% of files `unsupported` on slices 000 and 001; still one static binary.

## M2. Choose well, know when unsure (R2, R6, R7, R8, R9). Size L

1. The no-evidence gate first. It is a few lines.
2. Candidate builder, keeping stop words inside titles.
3. Features and weights in Go, loaded from a JSON file made by `cmd/eval`.
4. Three-part assessment in the report.
5. Policies `careful`, `balanced`, `fill`.

**Accept when**, on files not used for fitting: good names at least 50% overall and 45% on PDF; HTML no worse than today's 77%; accepted names at least 75% good in `balanced`; calibration error under 0.1; no LLM call with fewer than 8 content words.

## M3. Privacy you can check (R12). Size M

**Accept when:** the default sends nothing; the suite passes without a network; planted GPS, path and account markers never appear in outgoing text under any profile; the summary states how many files were sent.

## M4. Optional OCR worker (R10). Size L. Needs M2

**Accept when:** installed by one explicit command and never at run time; at least 25% of the image set gains a good name; median under 1 s per image on four cores; the main binary runs unchanged without it.

**Stop if** fewer than 10% of your own images gain a good name.

## M5. The LLM question (open questions 1 and 2). Size M. Needs M1, M0b

Compare systems B, D, E and F with human raters.

**Decide:** if an LLM adds under 10 points on files the ranker rejects, make it an opt-in extra. If choosing by number matches free writing, use only choosing.

## M6. Collections and damage (R11, R13). Size L. Needs M2

Exact and near copies, repeated lines, then salvage.

**Accept when:** copies cost no analysis; version families share a base name; at least 60% of PDFs with 30% lost give readable text; no hint travels more than one step.

## Not on the roadmap

Rust (R15), embeddings, topic models, object detection, evidence spreading between files, a desktop app. Each waits for a result from `findings/open-questions.md`.

## If you only do five things

1. M0, complete.
2. The no-evidence gate.
3. The PDF reader.
4. Legacy Office titles and the Tika gate.
5. The candidate ranker.

None needs a model file or a second language.
