# AI File Renamer

AI File Renamer is a CLI tool for automatically renaming files based on their content. It was inspired by a real-life need: cleaning up poorly named files, especially files recovered from a broken filesystem.

The default client analyzes files locally and copies verified results. Start with a dry run and keep a separate backup. An API key or relay URL alone grants no permission to upload files.

## Table of Contents

- [Boot.Dev Hackathon](#bootdev-hackathon)
- [Architecture](#architecture)
- [Features](#features)
- [Quick Start](#quick-start)
- [CLI Options](#cli-options)
- [API Reference](#api-reference)
- [Privacy and Security](#privacy-and-security)
- [Deployment](#deployment)
- [DevOps](#devops)
- [Roadmap](#roadmap)
- [Contributing](#contributing)
- [License](#license)
- [Acknowledgments](#acknowledgments)

## Boot.Dev Hackathon

I completed this project for the [Boot.Dev](https://www.boot.dev/) July 2025 Hackathon.

### LLM Usage

This project was developed with AI assistance to accelerate development. While the initial Go code structure was generated using ChatGPT, the codebase has undergone significant evolution through iterative development, debugging, and feature expansion. Having completed all Go courses and projects on Boot.Dev, I approached this as coding efficiently rather than "vibe coding". I can explain and maintain all components of the codebase.

**Note:** AI tools were less effective for DevOps configuration, with roughly 25% of responses being directly usable. Manual expertise was essential for the deployment and infrastructure components.

### Project Reflections

Initially, I envisioned a simple CLI tool to solve a personal problem: renaming poorly named files recovered from a damaged filesystem. What started as a basic file renamer evolved into a metadata-first recovery tool with optional AI fallback, multiple AI backends, robust DevOps configurations, and production-ready deployment options.

**Key learnings from this hackathon:**

One unexpected discovery was that scope creep can actually be beneficial. Adding the server API and multiple deployment options transformed what could have been a simple utility into a versatile platform. The original use case of filesystem recovery naturally led to features like smart filtering and concurrent processing that make the tool more robust overall.

I also learned that investing time in proper infrastructure really pays off. The Docker, Kubernetes, and CI/CD configurations took significant effort but made the project feel more professional and maintainable. Privacy considerations became increasingly important as I worked with the tool. The local Ollama option addresses real concerns about sending sensitive file content to external APIs.

**Challenges and trade-offs:**

The main limitation as the deadline approached was file type support. While the plugin-based extractor system is designed for easy extensibility, I prioritized building a solid foundation over breadth of formats. The current implementation handles common text files, PDFs, scanned PDF OCR, JSON, CSV, HTML, XML, MusicXML, Office documents, email, image metadata, and media metadata. A newer opt-in OCR preview is described [below](#local-text-recognition).

Another consideration is that AI calls should be used sparingly. The current client now extracts local metadata and high-signal snippets first, then sends compact evidence to AI only when the local confidence is low. This keeps token use down and avoids sending full file contents by default.

I may have over-engineered the DevOps infrastructure, but Lane's emphasis on making projects "as easy as possible to run" resonated strongly. The comprehensive deployment options, ranging from simple remote server usage to full Kubernetes deployments, demonstrate production-readiness while maintaining simplicity for end users.

**Outcome:**

The final result exceeded my initial expectations, providing a tool that's not only useful for my original problem but could serve a broader community of developers dealing with file organization challenges. The modular architecture and multiple AI backend options create a foundation for future enhancements and community contributions.

## Architecture

The client detects file types, runs registered extractors in bounded child processes and generates a local suggestion. Optional Ollama, OpenAI or relay analysis receives a selected sample only when it passes the evidence gate. The relay uses one explicitly configured OpenAI model. The separate `recovername` command builds local evidence plans and applies them by copying.

## Features

- Copy by default, preview and review with JSON and Markdown, explicitly requested in-place rename.
- Per-input outcomes, SHA-256 verification, collision handling, cancellation and bounded concurrency.
- Existing native format extractors and optional analysis tools, including Apache Tika.

See [local extraction, recovery evidence and measured M1 results](docs/m1.md) for format support, parser limits and optional fallback behavior.

## Quick Start

### Prerequisites

Use Go 1.27.5 or newer. The core client needs no model, API key, jq, Docker or service. Build the whole package so both the CLI and its parser worker are included.

### 1. Clone and Set Up

```bash
git clone https://github.com/djblackett/bootdev-hackathon.git
cd bootdev-hackathon
go mod download
mv -n .env.example .env
```

### Recommended Path

For the fastest path, put files in `files/input/` and run the client:

```bash
# Put your files here, or use the provided sample files
cp /path/to/your/files/* files/input/

# Run metadata-only first. Disable Tika when working offline.
go run ./cmd/client \
  --strategy metadata-only --disable-tika \
  --dry-run \
  --min-confidence-to-copy 0.75 \
  --report report.json \
  --review-report review.md

# Inspect review.md, then remove --dry-run or apply the reviewed report.
```

`report.json` is the machine-readable audit trail. `review.md` is the human-readable checklist with confidence bands, evidence sources, OCR quality/confidence details, reasons, warnings, and notes.

### Recovername scan and apply

The newer scan and plan workflow is available as `recovername`. It is designed for recovered files where the original names, extensions, or metadata may be unreliable. This command writes a reviewable JSON plan and optional Markdown review, and does not copy, rename, or delete files.

```bash
go run ./cmd/recovername scan ./testdata/recovered \
  --out rename-plan.json \
  --review-out rename-review.md \
  --no-timestamp
```

After review, copy the high- and medium-confidence planned files to an output directory:

```bash
go run ./cmd/recovername apply rename-plan.json \
  --output recovered-output
```

List only entries that need attention in the terminal:

```bash
go run ./cmd/recovername list-review rename-plan.json
```

List exact duplicate groups when the plan includes SHA-256 hashes:

```bash
go run ./cmd/recovername duplicates rename-plan.json
```

Check which optional extractors and services are available before a large scan:

```bash
go run ./cmd/recovername doctor
go run ./cmd/recovername doctor --tika-url http://127.0.0.1:9998
```

Preview the copy step without writing files:

```bash
go run ./cmd/recovername apply rename-plan.json \
  --output recovered-output \
  --dry-run
```

Low-confidence and no-confidence entries are skipped by default. Include them only after review:

```bash
go run ./cmd/recovername apply rename-plan.json \
  --output recovered-output \
  --include-low
```

Copy only the first item in each exact duplicate group:

```bash
go run ./cmd/recovername apply rename-plan.json \
  --output recovered-output \
  --skip-duplicates
```

### Experimental local naming

Preview M2 ranked alternatives, supporting signals and review decisions on a trusted terminal. Treat this output as private. Both commands use local evidence and leave the report or plan and publication decisions intact.

```sh
go run ./cmd/client --experimental-naming --explain README.md
go run ./cmd/recovername list-review --experimental-naming --all rename-plan.json
```

The client also accepts `--ascii-names` and `--name-bytes 60` for M2 previews. See the [M2 comparison and limitations](docs/m2.md) before interpreting acceptance bands.

`--unified-naming` previews the newer shared pipeline, which combines the recovery heuristics, M2 candidates and embedded metadata. It shows the evidence behind each name and marks it as informative or generic:

```sh
go run ./cmd/client --unified-naming --explain README.md
go run ./cmd/recovername list-review --unified-naming --all rename-plan.json
```

It is also local, private and preview-only. See the [M3.5 comparison and limitations](docs/m3.5.md).

### Local image analysis

`images` reads picture files without changing them. It reports format, size, stored details, colours, sharpness, damage, near-duplicates and a cautious category where the evidence allows one:

```sh
go run ./cmd/recovername images ./recovered-pictures
go run ./cmd/recovername images --json ./recovered-pictures > images.json
go run ./cmd/client --image-analysis --explain photo.webp
```

No model is involved and nothing is sent anywhere. It rarely suggests a name, because pixels alone do not say what a picture shows. JSON output can contain embedded text, so treat it as private. See [M4a](docs/m4a.md) for supported formats, accuracy and limits.

### Local text recognition

`ocr` reads the text in pictures and scanned PDFs with a locally installed Tesseract. It decides per file whether recognition is worthwhile, prepares the picture when that helps (turning, straightening, removing shadows or specks) and reports why each file was read, skipped, retried or given up:

```sh
go run ./cmd/recovername ocr ./recovered
go run ./cmd/recovername ocr --json ./recovered > text.json
go run ./cmd/client --local-ocr --explain scan.pdf
```

To see how recognised text would change suggested names, collect it during a scan and preview the plan:

```sh
go run ./cmd/recovername scan ./recovered --out rename-plan.json --local-ocr
go run ./cmd/recovername list-review --unified-naming --all rename-plan.json
```

Everything runs offline. Suggested names in the plan itself do not change, and names based on recognised text always need review. The output can contain sensitive text from your documents, so treat it as private. PDFs also need `pdftoppm`. The older `--ocr` and `--ocr-pdf` flags below are separate and still feed the plan's own suggestions.

Photos of signs and labels need a second engine, passed with `--ocr-command`. See [M4b.1](docs/m4b-1.md) for accuracy, speed, setup and limits.

### Local picture recognition

`vision` suggests what a picture shows, such as `boat harbour` or `chart`, when nothing in the file names it. It uses an optional 70 MB image model that you install yourself. The model compares pictures with a fixed list of 367 words. It cannot write text, and it often says nothing:

```sh
go run ./cmd/recovername vision --setup          # lists the three files to install
go run ./cmd/recovername vision ./recovered
go run ./cmd/recovername vision --ocr ./recovered   # read text first, look only where that fails
```

The program never downloads anything and sends nothing anywhere. **Every suggestion is unverified and needs review.** Between one in eight and one in four is wrong at least in part, depending on the pictures. `--local-vision` adds the same evidence to `recovername scan` and `client --explain`. Suggested names in the plan do not change. See [M4b.2](docs/m4b-2.md) for setup, GPU use, accuracy and limits.

### Where to start

```sh
go run ./cmd/recovername doctor                          # what is installed; every optional part may be missing
go run ./cmd/recovername collections scan ./recovered    # names, relations and groups, in one private folder
go run ./cmd/recovername collections review              # decide about the groups
go run ./cmd/recovername recover ./recovered             # what survives in damaged files
go run ./cmd/recovername collections plan                # a name and a folder for every file, for you to edit
```

These commands change no source file. The exit status is 0 when all went well, 1 for an error, and 3 for a valid but incomplete result. The next sections explain the single steps. For the structure of the program see [Application architecture](docs/application-architecture.md), for the desktop program, which is in internal development, [M8b.3](docs/m8b3.md), [previews of files](docs/m8b2c.md) and its [privacy architecture](docs/privacy-architecture.md).

### Analyze with a chosen amount of work

`analyze` is the shortest way to good names for a folder. It runs the local steps below in a sensible order, each only where it could still help, and prints a proposed name with its reasons for every file. Both programs have the same command:

```sh
go run ./cmd/recovername analyze ./recovered                                  # fast: no generative model
go run ./cmd/recovername analyze --check --profile balanced ./recovered       # what is installed, and how much work
go run ./cmd/recovername analyze --profile balanced --device gpu ./recovered
go run ./cmd/recovername analyze --profile deep --device gpu --budget 2h --journal work.journal --report names.json ./recovered
go run ./cmd/client analyze ./recovered                                       # the same command
```

| Profile | What it adds |
|---|---|
| `fast` (default) | stored content and details, damage and copies, Tesseract, labels from the small picture model |
| `balanced` | descriptions from a local vision-language model for pictures without a good name; a second reading attempt |
| `deep` | descriptions for photos that were only labelled; more pages; one more reading of difficult pages |

The profile sets the amount of work. Which names you want is a separate choice: `--goal descriptive`, `--no-categories`, or `--propose supported` for names from the file's own words only.

- **Nothing is renamed, sent or downloaded.** Every name is a proposal, marked `confirm` or `check`. Names from a picture model are always `check`.
- **Every optional part may be missing.** The report says what was skipped for that reason. `--require describe` refuses to start instead.
- **Limits end a run cleanly.** After `--budget`, `--max-pictures` or Ctrl+C you still get a valid report that says what is missing, with exit status 3. With `--journal`, the same command goes on where it stopped.

Put options before the files. Reports and journals hold private text. See [M5c](docs/m5c.md) for accuracy, times and limits of each profile.

### Which files belong together

`relate` finds files with the same content and, with `--inspect`, files that also sit inside documents and archives, sidecars and checksum lists. Every relation says what it rests on, from `proven` (equal checksums) to `insufficient` (several files fit).

```sh
go run ./cmd/recovername relate ./recovered                       # copies
go run ./cmd/recovername relate --inspect ./recovered             # also inside ZIP, TAR, Office, OpenDocument and PDF files
go run ./cmd/recovername relate --damaged ./recovered              # also cut-off and damaged copies
go run ./cmd/recovername relate --text ./recovered                 # also documents with the same or similar text
go run ./cmd/recovername relate --versions ./recovered             # also versions of documents and their order
go run ./cmd/recovername relate --references ./recovered           # also invoices, orders and reports that name each other
go run ./cmd/recovername relate --pictures ./recovered             # also pictures that look alike
go run ./cmd/recovername relate --crops ./recovered                # also pictures that are part of another
go run ./cmd/recovername relate --from names.json                 # from a report of analyze, without opening a file
go run ./cmd/client relate ./recovered                            # the same command
```

It deletes, moves and renames nothing, and doesn't claim to know which copy is the original. With `--damaged` it also finds cut-off copies, damaged copies and fragments ([M6b](docs/m6b.md)). With `--text` it finds one text in several formats, parts and versions of texts, and forms that were filled in more than once ([M6c.1](docs/m6c-1.md)).

`--versions` puts documents in order only if they state it, for example with a version number. File names and file times never count. `--references` compares invoice, order, report and project numbers without showing them, and leaves a reference open when several documents fit. All of this is `possible`, not certain. Numbers are forgotten after the run unless you add `--keep-ids` ([M6c.2](docs/m6c-2.md)).

`--pictures` finds pictures that were saved again, resized, turned or damaged, versions of one page, and pictures that differ in one place. Only equal pixels at full size are `proven`. All else is `possible` at most, because a second photograph from the same spot can look like a copy. Small copies of the pictures stay in memory and are never written to a file ([M6c.3](docs/m6c-3.md)).

Reports hold paths and stored names, and the journal more than that, so keep both private. See [M6a](docs/m6a.md).

### Names from related files

`combine` uses what related files say to suggest names for files that have none, such as a cut-off copy of a report or a text saved in another format. It reads two finished reports, so nothing is recognised again:

```sh
go run ./cmd/recovername analyze --report names.json ./recovered
go run ./cmd/recovername relate --from names.json --versions --stated --damaged --crops --report relations.json
go run ./cmd/recovername combine --from names.json --relations relations.json
go run ./cmd/client combine --from names.json --relations relations.json      # the same command
```

- **It borrows evidence, never file names.** Each suggestion says which file it comes from, how the two are related and what speaks against it.
- **Uncertain relations give marked names only,** such as `regional-population-report-possible-fragment.pdf`. Numbers, dates, people and organisations never cross them. `--verified-only` leaves these names out.
- **A file's own name always stays.** Invoices and orders that name each other, and forms filled in twice, don't share names.
- **Nothing is renamed,** and every suggestion needs review.
- **For folders with many copies,** `--compact` writes a much smaller report with the same facts.

In tests, a third of the unnamed documents got a usable name. For pictures the gain was small. If a folder holds many copies, `analyze --reuse-copies` opens only one of each. See [M6d](docs/m6d.md).

### Review files that belong together

`collections` runs the steps above, groups related files, and lets you decide about each group. Then it writes a plan with a folder and a name for every file:

```sh
go run ./cmd/recovername collections scan ./recovered     # analyse, relate and group
go run ./cmd/recovername collections list                 # what was found
go run ./cmd/recovername collections review               # go through it: accept, reject, rename, take files out
go run ./cmd/recovername collections plan                 # write recovery-review/plan.json
go run ./cmd/recovername collections check                # test the plan after you edited it
go run ./cmd/client collections list                      # the same command
```

- **Every group has one reason,** such as equal files, versions of a document, damaged copies or one picture saved again. Forms, logos and licence texts are listed apart and connect nothing.
- **Your decisions are kept** in `recovery-review` and stop counting when a file behind them changes.
- **Nothing applies the plan.** No file is moved, copied, renamed or deleted.
- **It doesn't rebuild whole projects.** Put groups together yourself with `collections merge`.

In a test with 979 files, 16 of 415 groups had a member that didn't belong, mostly versions. Look before you accept. The folder `recovery-review` holds paths and titles, so keep it private. See [M6e](docs/m6e.md) for a complete example and all options.

### Parts of damaged files

A PDF or Office file that was cut off often still holds whole pictures and readable text. `recover` shows them, and writes them to a new folder if you ask for it:

```sh
go run ./cmd/recovername recover ./damaged                        # show only
go run ./cmd/recovername recover --output ./rescued ./damaged     # write to the new folder ./rescued
go run ./cmd/recovername analyze --recover-damaged ./damaged      # use the surviving text to propose names
```

- **It works for** PDF, ZIP, Word, Excel, PowerPoint and OpenDocument files that lost their end, their index or a part in the middle.
- **It repairs nothing and invents nothing.** Only whole parts are written, as they were stored. Text is put into a new file that marks what is missing.
- **Every new folder has a `manifest.json`** with the source, the byte range and the checks of each part.
- **Sources never change,** and nothing is overwritten. Exported files are not checked for viruses.

In a test, 142 of 180 cut-off PDF files got a name for review, where none had one before. See [M7c](docs/m7c.md) for the export, and the [summary](docs/m7-summary.md) for formats and limits.

### Names from all local evidence

`suggest` combines stored titles, page text and what a picture shows. It starts with the cheapest evidence and stops when a name is good enough:

```sh
go run ./cmd/recovername suggest ./recovered                  # no extra tools needed
go run ./cmd/recovername suggest --ocr --vision ./recovered   # with Tesseract and the picture model
```

Each name comes with its sources, how specific it is, how sure the evidence makes it, and what would help if it isn't good enough. `--goal descriptive` leaves out plain categories such as `castle`, and `--goal specific` adds dates that the file states. The command writes nothing and sends nothing anywhere. **Names are previews and need review.** On test pages with a known heading, about two in three first suggestions were right. `--fused-naming` shows the same names in `client --explain` and `recovername list-review`. See [M4c](docs/m4c.md) for accuracy and limits.

### Would a language model help? (experiment)

`escalate` reads a `suggest --json` report and shows which files could gain from a language model on your own computer, and why. It uses no model unless you name one with `--model`, and it writes nothing:

```sh
go run ./cmd/recovername suggest --json ./recovered > report.json   # private
go run ./cmd/recovername escalate report.json
```

In tests, small text models did not improve names enough to be worth using. See [M5a](docs/m5a.md).

Models that look at pictures did much better. `--look` shows pictures to an optional vision-language model, for names such as `cat-on-jeep-hood` instead of `car`:

```sh
go run ./cmd/recovername escalate --setup              # lists the files to install
go run ./cmd/recovername escalate --look report.json   # asks about pictures without a descriptive name
```

The program starts the model itself, without network access where the system allows it, and stops it again when memory runs short. A graphics card is strongly recommended; the processor is used only with `--device cpu`. **Every such name is a guess that needs review, and nothing is renamed.** See [M5b](docs/m5b.md) for models, speed, accuracy and limits.

Use `cmd/client` when you want AI fallback or the older report-review workflow. Use `recovername scan` and `recovername apply` when you want the safer recovered-files workflow: scan first, inspect the plan, then copy reviewed names into a new output directory.

Optional Tika evidence can be added without making Tika mandatory:

```bash
go run ./cmd/recovername scan ./recovered \
  --out rename-plan.json \
  --tika-url http://127.0.0.1:9998
```

Use `--require-tika` only when a missing Tika server should fail the whole scan. Otherwise Tika failures are recorded as per-file warnings and the plan is still written.

Siegfried can be enabled as an optional format-identification evidence provider:

```bash
go run ./cmd/recovername scan ./recovered \
  --out rename-plan.json \
  --siegfried \
  --siegfried-timeout 10s
```

If `sf` is not installed, the scan still completes and records a warning in the plan.

ExifTool can be enabled for image/media metadata evidence:

```bash
go run ./cmd/recovername scan ./recovered \
  --out rename-plan.json \
  --exiftool \
  --exiftool-timeout 15s
```

ExifTool only runs for files that native detection identifies as image or media-like. If `exiftool` is not installed, the scan still completes and records warnings for those files.

ffprobe can be enabled for audio/video technical metadata:

```bash
go run ./cmd/recovername scan ./recovered \
  --out rename-plan.json \
  --ffprobe \
  --ffprobe-timeout 15s
```

ffprobe only runs for files that native detection identifies as audio/video-like. Tool failures are recorded per file and do not stop the batch.

JHOVE validation can be enabled with:

```bash
go run ./cmd/recovername scan ./recovered \
  --out rename-plan.json \
  --validate \
  --jhove-timeout 30s
```

JHOVE does not generate names. It only adds validation status and warnings to the evidence model.

Tesseract OCR can be enabled for image-like recovered files:

```bash
go run ./cmd/recovername scan ./recovered \
  --out rename-plan.json \
  --ocr \
  --ocr-lang eng \
  --ocr-timeout 60s
```

Scanned PDF OCR can be enabled separately. It uses Poppler's `pdftoppm` to rasterize the first few pages, then passes those page images to Tesseract only when native/Tika text evidence is weak:

```bash
go run ./cmd/recovername scan ./recovered \
  --out rename-plan.json \
  --ocr-pdf \
  --ocr-pdf-pages 2 \
  --ocr-lang eng \
  --ocr-pdf-timeout 90s
```

OCR is disabled by default and is treated as cautious evidence because recognized text can be noisy. OCR evidence includes simple quality metadata such as word count, line count, average Tesseract confidence when TSV output is available, and quality band so weak OCR remains low confidence while usable OCR with date evidence can become a medium-confidence review candidate. Missing or failing Tesseract or Poppler is recorded per file and does not stop the batch.

### Optional Tool Setup

**None of these is required.** The app works without external tools, but recovered media, image, and scanned-document batches improve when these are installed:

| Tool | Used For | Enables | Typical package |
|------|----------|---------|-----------------|
| Apache Tika | Broad document text and metadata fallback | `--tika-url` / `TIKA_URL` | Docker sidecar |
| ExifTool | Image and media embedded metadata | image titles, camera timestamps, GPS dates | `exiftool` / `libimage-exiftool-perl` |
| ffprobe | Audio/video technical metadata and tags | media duration, codecs, title/date tags | `ffmpeg` |
| Siegfried | Format identification for recovered files | PRONOM-style format IDs | `siegfried` / `sf` |
| JHOVE | Preservation validation | validation status and warnings | `jhove` |
| Tesseract | OCR for image-like files | `analyze`, `ocr`, `--local-ocr`, `--ocr` | `tesseract-ocr`, plus `tesseract-ocr-fra` for French |
| Poppler `pdftoppm` | PDF page rasterization | scanned PDFs in `analyze`, `ocr`, `--local-ocr` and `--ocr-pdf` | `poppler-utils` / `poppler` |
| SigLIP 2 with ONNX Runtime | labels for pictures | `analyze`, `vision`, `--local-vision` | see `recovername vision --setup` |
| Qwen3.5 2B with llama.cpp | descriptions of pictures | `analyze` with `balanced` or `deep`, `escalate --look` | see `recovername escalate --setup` |

On Debian/Ubuntu-style systems, the common local tools are usually:

```bash
sudo apt-get install libimage-exiftool-perl ffmpeg tesseract-ocr poppler-utils
```

On macOS with Homebrew:

```bash
brew install exiftool ffmpeg tesseract poppler siegfried
```

`recovername doctor` and `analyze --check` show which of them were found. The two models take about 0.1 GB and 2 GB; the program explains how to install them and never downloads them itself.

Warnings such as `exiftool not available; image EXIF metadata skipped` mean the scan continued safely, but that evidence source was unavailable. Install the relevant tool or omit that optional flag if the warning is expected.

### 2. Choose processing permissions

```bash
go run ./cmd/client --input recovered --dry-run --report preview.json
go run ./cmd/client --input recovered --local --model mistral --dry-run
go run ./cmd/client --input recovered --provider openai --allow-external --model "$AI_MODEL" --dry-run
go run ./cmd/client --input recovered --provider relay --allow-external --model "$AI_MODEL" --dry-run
```

## CLI Options

Use `go run ./cmd/client --help` for every option. The [M0 operating guide](docs/m0.md) covers failure recovery, undo, privacy boundaries and compatibility.

| Option | Effect |
|---|---|
| `--input` / `--output` | Read from `files/input` and copy into `files/output` by default. Keep output outside input. |
| `--dry-run` / `--rename` | Preview only or opt into verified in-place renames. A dry run can still send evidence under the selected network policy. |
| `--workers` / `--parser-timeout` | Default 4 workers, range 1–32, and 30 seconds per native parse. |
| `--strategy` | `auto` uses local suggestions first. `metadata-only` disables AI. `ai-only` requests AI on eligible samples and keeps local fallback on failure. |
| `--local` | Loopback Ollama. `OLLAMA_HOST` must be the complete local `/api/generate` URL. |
| `--allow-external` | Permits external services. Each remote AI provider also needs `--provider` and an explicit model. Remote Tika receives complete files. |
| `--disable-tika` | Ignore `TIKA_URL`. Local Tika is optional. A Docker service name counts as external. |
| `--report` / `--review-report` | Write a new private JSON / Markdown file. Choose a fresh path on every run. |
| `--quiet` / `--json-summary` / `--debug` | Suppress progress, emit JSON statistics or return per-file failures after writing reports. |

```bash
go run ./cmd/client --list-pending preview.json
go run ./cmd/client --set-review-status preview.json --review-entry 'example.txt=accepted'
go run ./cmd/client --apply-accepted preview.json
go run ./cmd/client --undo-report preview.json --dry-run
```

## API Reference

The optional relay accepts authenticated POSTs at `/suggest-filename` and `/suggest-filenames`. Use TLS and `Authorization: Bearer <AI_SERVER_TOKEN>`. Send JSON containing `content`, `model` and `evidence_only: true`. The batch endpoint accepts an object with a `requests` array of 1–8 such items. A successful single result includes `filename`. Inspect each batch result in `responses` for errors. Request bodies are limited to 64 KiB. The server admits ten requests per second and four concurrent requests per process.

## Privacy and Security

Local-only is the default even with configured credentials. Filesystem paths, suggestions and evidence plans are sensitive. Before using an external provider, read the [network policy and owner actions](docs/m0.md#privacy-and-owner-actions). Do not publish local reports.

## Deployment

The relay requires `AI_MODEL`, `AI_SERVER_TOKEN` and `OPENAI_API_KEY`. Existing deployments require owner intervention. See the operating guide before enabling traffic.

## DevOps

Run `go test ./...`, `go test -race ./...` and `go vet ./...`. The HTTP tests use loopback fixtures. The [M0 baseline](docs/m0.md#baseline) records the recovery probes and limitations.

## Roadmap

M0 targets operational safety and privacy. Format recognition, OCR improvements and evaluation of naming quality are separate milestones.

## Contributing

1. Fork the repository
2. Create a feature branch (`git checkout -b feature/amazing-feature`)
3. Commit changes (`git commit -m 'Add amazing feature'`)
4. Push to branch (`git push origin feature/amazing-feature`)
5. Open a Pull Request

## License

This project is licensed under the MIT License.

## Acknowledgments

- Built for the [Boot.dev](https://boot.dev) Hackathon.
- Powered by [OpenAI](https://openai.com) and [Ollama](https://ollama.com).
- OCR support via [Tesseract](https://github.com/tesseract-ocr/tesseract) and PDF rasterization via [Poppler](https://poppler.freedesktop.org/).
