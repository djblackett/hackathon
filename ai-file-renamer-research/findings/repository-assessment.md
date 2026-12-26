# Assessment of the current repository

Deliverable 2. Findings only; what to do about them is in `decisions/`.

Inspected: `https://github.com/djblackett/hackathon`, commit `17805d8` (2026-05-15), on a clone. Nothing was changed. "Measured" means run here on 2026-12-26 with Go 1.27.5 on a 4-core Xeon container without a GPU. Raw output is in `evidence/results/`.

## What already exists and works

Do not rebuild these.

| Area | Where | State |
|---|---|---|
| Structured extraction (`ExtractedFileInfo`, ranked `TextSample`s, warnings) | `internal/extractors/types.go:14` | Good foundation for everything proposed here |
| Content-first type detection | `internal/filetype/detect.go:26` | PDF, JPEG/PNG/GIF, ZIP family, tar, gzip, and text heuristics |
| Extractors | `internal/extractors/` | text, Markdown, RTF, CSV, PDF, JSON, notebooks, EPUB, OpenDocument, OOXML, archives, HTML, XML/MusicXML, email, image properties, media tags |
| Evidence ranking and naming | `internal/analysis/evidence.go:17`, `filename.go:39` | One score per snippet; the single best snippet becomes the name |
| LLM fallback below 0.75 with compact evidence | `cmd/client/main.go:283` | Works; sends at most 2,000 characters by default |
| Tika client, ExifTool and FFprobe calls | `internal/tika/`, `image.go:89`, `media.go:80` | Optional and degrade with a warning |
| Copy by default, reports, review, apply, undo | `cmd/client/main.go:443` onward, `internal/report/` | Useful and well tested |
| Tests | `go vet` clean, `go test ./...` passes | Coverage 74% client, 87% analysis, 75% extractors, 48% filetype, 1% ai |

## Finding 1: the LLM threshold is not the main problem; false confidence is

The app already avoids the LLM for most text files. It does so by accepting names that are often wrong.

On 120 labelled public documents, the app accepted 53 names at or above its 0.75 threshold. **24 of the 53 (45%) were good.**

| App confidence | Files | Good |
|---:|---:|---:|
| 0.95 (titles, headings, headers) | 22 | 82% |
| 0.83 (`pdf-first-text`, `text-summary`) | 22 | 27% |
| 0.75 to 0.80 | 9 | 0% |

Why: the score is close to a lookup on the snippet's source name plus fixed bonuses (`evidence.go:51`, `evidence.go:154`, `filename.go:59`). `pdf-first-text` has weight 0.72, gets +0.06 for four or more words and +0.05 for three or more, and lands on 0.83 whatever it says. Across 980 files the app produced only 15 distinct confidence values, and four of them cover 93% of the files it could read. The first line of a PDF or text file is usually a letterhead, an agency or a page number.

The repository's own samples show it: Aristotle on motion becomes `some-things-only-actually-potentially` (0.83), and "You Are My Sunshine" becomes `you-my-sunshine` (0.95) because "are" is a stop word.

After an LLM call, confidence is set to exactly 1 (`main.go:310`), whatever came back.

## Finding 2: a normal recovery folder stops at the first unreadable file

`WalkInfo` returns any extraction error to `filepath.WalkDir`, which ends the walk (`extractors.go:82-85`). The report is written after the walk, so none is written.

Measured: pointed at 980 real files, the app handled 2, printed `unknown filter LZWDecode` and exited with status 1 and no report. Of those 980, 44 raise an error or exceed 20 seconds. In a second, untouched slice, 67 of 976 did.

`corrupt_test.go` covers unreadable files only one at a time, so the tests do not catch this.

## Finding 3: `--rename` can destroy files

`main.go` computes a collision-free path, then the rename branch ignores it and calls `RenameFileWithExtension` (`main.go:384`, `internal/utils/files.go:15`), which is a plain `os.Rename` onto the shared name.

Measured: three files with the same heading and different bodies, renamed in place. **One file was left.** The summary reported all three as copied. Copy mode is not affected. Dry run shows safe `-2`, `-3` names, so a preview does not reveal it.

## Finding 4: unsupported files disappear silently, and Tika is never asked

If no extractor matches, or the type is not in `--types`, the file is dropped with no report entry and no warning (`extractors.go:71-74`, `extractors.go:109`).

| Slice | Files | Never mentioned in any report | Error or timeout |
|---|---:|---:|---:|
| govdocs1 000 | 980 | 305 (31%) | 44 (4%) |
| govdocs1 001 | 976 | 243 (25%) | 67 (7%) |

Most are legacy `.doc`, `.xls` and `.ppt`. That mix reflects 2009 government sites; a personal disk will differ.

The Tika fallback cannot rescue them by default. The type check at `extractors.go:72` runs first, and neither `unknown` nor `doc` is in `defaultFileTypes` (`main.go:42`). Measured with a mock Tika server: 0 requests by default, 4 requests and correct names with `--types unknown,doc`.

## Finding 5: most LLM calls in auto mode carry nothing to work with

| What triggers a call | Slice 000 | Slice 001 |
|---|---:|---:|
| Files below 0.75 | 246 | 231 |
| Images, where the prompt holds only format and dimensions | 113 | 50 |
| PDFs whose text the current library lost or garbled, but PDFium reads | 56 | 88 |
| **Together** | **169 (69%)** | **138 (60%)** |

The client is text-only, so for an image without ExifTool data the model sees `png image 8x8` and can only invent. ExifTool is also absent from the project's Docker image, as is FFprobe (`Dockerfile`, stage 2).

## Finding 6: PDF extraction is the weakest link

| 484 PDFs in two slices | Files | |
|---|---:|---:|
| PDFium returns text from the first three pages | 479 | 99% |
| The app produces any name other than `unidentified-content` | 251 | 52% |
| The app errors or exceeds 20 seconds | 89 | 18% |

The pinned `ledongthuc/pdf` (May 2025) also joins words across lines (`courtsouthern-illinoisdavid`). `GetPlainText` reads the whole document although only the first line is used (`pdf.go:27`). The library's own page says that it is incomplete, weak on encrypted files, and can panic on malformed streams. A December 2026 version exists and was **not tested here**.

## Finding 7: type detection misses whole families

Measured with `--explain` on extensionless files:

| Input | Result |
|---|---|
| WAV, WebP, TIFF, legacy Word | `no extractor`. Audio and video are recognised only by extension (`detect.go:211`) |
| UTF-16 or Latin-1 text | `no extractor` |
| UTF-8 text with a multi-byte character across byte 8,192 | `no extractor`, because the sample is cut mid-character (`detect.go:131`) |
| JSON over 8 KiB | Not JSON, because `json.Valid` sees a truncated sample (`detect.go:144`) |
| A letter whose lines contain commas | CSV at 0.95, named after its first sentence (`detect.go:279`) |

Correct type family over 968 extensionless files: app 61%, libmagic 97%, Magika 94%.

## Finding 8: names are English and ASCII only

`wordPattern` is `[a-zA-Z0-9]+` (`filename.go:23`) and `Sanitize` keeps `[a-z0-9-_]` (`sanitize.go:8`). `Procès-verbal de la réunion` becomes `proc-verbal-de-la-union`. Greek and Chinese headings become `unidentified-content`. The random-text check counts only the vowels a, e, i, o, u (`evidence.go:227`), so any other script looks random.

## Finding 9: LLM error handling

| Case | Measured result |
|---|---|
| More than 100 failures | **Hangs forever.** `errChan` holds 100 and is drained only after `wg.Wait()` (`main.go:266`, `:400`) |
| 60 failures and one good file | The report lists 1 of 61 files |
| Ollama answers 404 (model not pulled) | Status is unchecked (`ollama_client.go:47`); the file is copied to a hidden file named `.txt` with confidence 1 |

## Finding 10: the default cloud path no longer has a model

The default model is `gpt-3.5-turbo` (`main.go:248`), and the second step of `ai-only` is hard-coded to `gpt-3.5-turbo-0125` (`openai_client.go:76`). OpenAI's deprecations page lists both as shut down on 23 October 2026, with `gpt-4` and `gpt-4-1106-preview`. `gpt-4o`, the last name on the relay server's allowlist (`cmd/server/main.go:25`), is listed for 14 January 2027. I did not call OpenAI or the relay.

## Finding 11: privacy and security

- With no OpenAI key and the example `.env` in place, `auto` sends evidence to the public relay on Fly.io. That is documented, but it happens without a prompt.
- All ExifTool fields go into the evidence sent out: absolute directory, GPS position, owner name and serial number (`image.go:71`, `filename.go:146`). Measured with a stub that returns ExifTool-style fields. A file path is not content, but it can say as much.
- The server logs its whole configuration, including the API key (`cmd/server/main.go:41`), and every suggested name. It has no authentication, rate limit or body limit.
- ZIP members are read without a size limit (`office.go:479`, `detect.go:323`), so a small archive can exhaust memory.
- No parser runs in a separate process and none has a timeout; two PDFs in each slice ran past 20 seconds.
- `jsonExtractor.Extract` builds a shell command from the file path (`json.go:20`). Go's `%q` does not stop `$(...)` in a double-quoted shell string. Only the unused `Walk` reaches it, so this is dormant.

## Finding 12: performance

Extraction runs on one goroutine inside the walk. Only naming, copying and LLM calls run in parallel, with no limit (`main.go:393`). A batch of 936 files that do not error took 15.7 s wall and peaked at 502 MB. The README's "configurable concurrency" has no matching flag.

## Smaller points

- `CLAUDE.md` says that there is no test suite; there is one. An agent reading it will be misled.
- The README says MIT, but the repository has no LICENSE file.
- `ocr.go` returns a fixed string and is unused.
- `CompactEvidence` cuts at a byte offset and can split a character (`filename.go:167`).
