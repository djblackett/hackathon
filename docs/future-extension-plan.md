# Future Extension Plan

This plan covers the remaining roadmap items that are larger than the current metadata-first workflow. The current baseline is:

- `cmd/client` supports metadata-first copy/report/apply workflows with optional AI fallback.
- `recovername` supports scan, Markdown review, terminal review listing, and safe copy-apply from a plan.
- Reports include confidence bands, evidence sources, reasons, warnings, and review status.
- The server supports single and batch filename suggestion endpoints.

## 1. Broader OCR for Scanned PDFs

Goal: extract cautious text evidence from scanned PDFs without making OCR mandatory.

Status: baseline implemented for `recovername scan --ocr-pdf`.

Implemented:

- Added optional PDF rasterization with `pdftoppm` from Poppler.
- Added `recovername scan --ocr-pdf` for PDFs that have little or no native/Tika text.
- Rasterizes a capped number of leading pages with `--ocr-pdf-pages`.
- Feeds generated page images into Tesseract and stores `pdf-ocr` evidence.
- Keeps OCR-only PDF evidence cautious by marking it as OCR evidence and preserving review warnings.
- Stores OCR word, line, character, average confidence, and quality metrics so naming can distinguish weak OCR from usable OCR.

Remaining extensions:

- Add layout-aware text cleanup for multi-column scans.
- Add language auto-selection once detection quality is validated.
- Add optional full-document OCR for users who accept slower scans.

## 2. Audio Transcription Naming

Goal: use speech transcription as optional evidence for voice recordings.

Implementation outline:

- Add `--transcribe` to `recovername scan`.
- Use the existing Whisper client shape as the integration point.
- Run only for audio/video-like files and only when explicitly requested.
- Store transcript preview in evidence with a `transcript` source.
- Keep transcript-only names conservative because recordings may start with greetings or unrelated chatter.

Acceptance criteria:

- Missing Whisper backend or credentials records a warning.
- Short meeting audio with clear opening context can produce a useful reviewable name.
- Transcription evidence is capped and never stored as full raw transcript by default.

## 3. File Deduplication

Goal: identify duplicate recovered files before copying them into output.

Status: implemented for exact SHA-256 duplicates in `recovername`.

Implemented:

- `recovername duplicates rename-plan.json` lists exact duplicate groups.
- `recovername apply --skip-duplicates` copies only the first item in each SHA-256 group.
- Duplicate skipping is explicit and opt-in.

Possible future enhancement:

- Add duplicate group counts to the plan summary itself.

## 4. Automatic Language Detection

Goal: annotate extracted text evidence with a likely language to help future OCR and AI prompts.

Implementation outline:

- Start with lightweight heuristic detection for common Latin-script languages.
- Store language as metadata such as `language: en`.
- Let OCR choose a language only when user passes `--ocr-lang auto`.
- Keep default OCR language as `eng` until detection quality is validated.

Acceptance criteria:

- English text is detected reliably enough for metadata annotation.
- Unknown or mixed-language text is marked `unknown`, not guessed aggressively.
- Language metadata appears in plans and Markdown review when available.

## 5. Desktop App

Goal: provide a safer UI for non-terminal review and apply workflows.

Implementation outline:

- Treat `recovername` as the backend contract.
- First version should wrap:
  - scan directory
  - view plan rows
  - filter low confidence, warnings, conflicts
  - edit suggested names
  - apply to output directory
- Avoid adding AI-specific UI until the local workflow is polished.

Acceptance criteria:

- The UI never mutates source files.
- The UI can load and save existing `rename-plan.json` files.
- Apply behavior matches `recovername apply`.
