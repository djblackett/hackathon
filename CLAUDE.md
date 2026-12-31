# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## Project

AI File Renamer: a Go CLI + HTTP server that renames poorly-named files based on their content. Built for the Boot.dev July 2025 hackathon. Go 1.27.5.

## Commands

```bash
# Run the CLI (defaults: files/input -> files/output, local analysis, verified copy)
go run ./cmd/client

# Run the relay server (cmd/server) locally
go run ./cmd/server/main.go   # listens on $PORT or :8080

# Build binaries
go build -o filename-fixer ./cmd/client
go build -o relay-server ./cmd/server/main.go

# Dependency hygiene
go mod download
go mod tidy

# Docker builds (multi-stage)
docker build -f Dockerfile -t ai-file-renamer .         # client
docker build -f server.Dockerfile -t relay-server .     # server

# Local stack with Ollama
docker compose -f ollama.docker-compose.yaml up ollama -d
docker exec -it ollama ollama pull mistral
go run ./cmd/client --local --model mistral --dry-run

# Deploy server to Fly.io
fly deploy
```

Tests live beside the packages in `*_test.go` files. Run `go test ./...`, `go vet ./...`, `go test -race ./...` and `gofmt -l cmd internal`. Tests include local HTTP servers and disposable parser subprocesses. The nested module needs its own run: `go test -C workers/vision ./...`. Run the full packages with `go run ./cmd/client` and `go run ./cmd/recovername`.

## Architecture

- `cmd/client/batch.go` snapshots paths, dispatches bounded workers and writes the final report. A process per active parser worker allows the parent to kill a hung parser. Output publication uses `internal/utils.Publish`.
- `internal/extractors` owns the client registry and structured evidence. `internal/app` coordinates the separate recovername scan, which has its own evidence model and native worker.
- `internal/naming` holds the frozen M1/M2 naming paths and the opt-in unified pipeline (`Unify`). New local evidence producers should emit `evidence.Fact` values instead of adding naming rules. See [M3.5](docs/m3.5.md).
- `internal/imaging` analyses pictures locally for `recovername images` and the opt-in `--image-analysis` preview, in disposable workers. `internal/evidence/image.go` separates observed, embedded and inferred values; only stored text may become a `Fact`. Importing it registers extra decoders globally, so existing extractors must check the format they accept. Rust under `evaluation/image/rust` is benchmark code only. See [M4a](docs/m4a.md).
- `internal/ocr` decides whether a picture or PDF page needs recognition, prepares it in a disposable worker and runs Tesseract or an optional engine program, for `recovername ocr` and the opt-in `--local-ocr` previews. `internal/evidence/reading.go` records every decision. Recognised text is always an inferred `Fact`, so it can suggest a name for review but never an accepted one. The older `--ocr` and `--ocr-pdf` extractors feed M1 plans and must keep their output. See [M4b.1](docs/m4b-1.md).
- `internal/vision` suggests what pictures show, for `recovername vision` and the opt-in `--local-vision` previews. Pictures are decoded in a disposable worker; `workers/vision` is a separate Go module whose program runs the image model through ONNX Runtime. Nothing is downloaded, and everything else works without it. `vocabulary.json` holds every word that can appear; after changing it, rebuild `pack.json` with `evaluation/vision/pack.py`, which also refreshes the golden test shared by `decide.go` and `decide.py`. Results use `evidence.Visual`; they are always inferred, never accepted, and embeddings are never stored. See [M4b.2](docs/m4b-2.md).
- `naming.Fuse` (`internal/naming/fuse.go`) combines all evidence for `recovername suggest` and the opt-in `--fused-naming` previews. `internal/evidence/item.go` gives every source its own measure and an ordinal strength; never compare OCR confidence, label scores and producer weights as numbers. Every part of a name needs its own evidence, and agreement counts only across channels. `next.go` decides whether more recognition is worthwhile, `internal/app/suggest.go` runs it, and `unresolved.go` describes what is left without sending or running anything. `internal/ocr/layout.go` feeds fusion; `facts.go` beside it is frozen. See [M4c](docs/m4c.md).
- `internal/reason` decides whether a file could gain from a language model (`Triage`, `Policy`), builds the smallest request and checks the answer. It must stay free of clients, file access and processes; a test enforces that. Every word of an accepted name has to be in the data shown. `ai.Local` is its only transport: loopback Ollama, structured answers, no other provider, and it refuses installed names that stand for cloud models. `ai.Local` serves only `recovername escalate`, an experiment that reads a `suggest --json` report and writes nothing; `Triage` and `Looks` also route `analyze`. No default may start using a model. See [M5a](docs/m5a.md).
- `internal/vlm` runs an optional vision-language model for `analyze` and `escalate --look`: a supervised `llama-server` with fixed limits, one request at a time, no network on Linux, and no automatic move to the processor. `Models` pins each model by checksum; add one only with measurements from `evaluation/look`. Change `Version` when a request or limit changes answers, or the journal reuses old ones. `internal/reason/look.go` holds the questions and checks. `internal/resources` reads free memory; under WSL the Windows commit limit counts, not `free`. Tests use the stand-in server in `internal/vlm/vlmtest`. See [M5b](docs/m5b.md).
- `internal/app/pipeline.go` is the one place that takes files through recognition: open, measure, label, read, read again, describe, each over the whole batch, so that only one model is loaded at a time. `Suggest` and `Analyze` both run on it, and `Suggest` must keep M4c's output, except for the title rule of M6a (`Seen.unmarked`). `profile.go` holds the limits of `fast`, `balanced` and `deep`; `Naming` (goal, categories, support) is separate and must stay so. `limits.go` decides whether work may start. Every stage logs what it did and why, and a limit or a missing part is never logged as a failure. `propose.go` compares the evidence with a model's answer; the model never sees other names. `internal/analyzecmd` is the `analyze` command of both programs. Call `app.WorkerMain` first in any main or `TestMain` that uses the package. Everything is a proposal; nothing applies it. See [M5c](docs/m5c.md).
- `internal/relate` relates file contents for `relate` (both programs, `internal/analyzecmd/relate.go`, `internal/app/relate.go`). It must stay free of files, processes and network; a test enforces that. Only equal SHA-256 is `proven`, and only copies chain. Match through hash maps, never by comparing all pairs, and keep one record per content. `internal/parts` looks inside files in a disposable worker, never writes an entry to disk and never uses an entry name as a path; change its `Version` when results change, or the journal reuses old ones. Stored ids are sealed and must not reach a report, and checksums only with `--digests`. See [M6a](docs/m6a.md).
- `relate --damaged` finds files that begin another or share parts. `relate.Plan` says what to read, `internal/app/cut.go` reads it, `internal/chunk` cuts files by content, `parts.Shape` checks structure in the parser process. A relation states compared bytes; `Reading` states what they suggest, is never proven and is never passed along a chain. No reading may be `likely`: damaged copies missed the 1 % target on held-out files, and a later edit passes for the original of a cut-off file. Raising a strength needs new held-out files. `--memory` bounds what is kept. Without the flag, reports must not change. See [M6b](docs/m6b.md).
- `relate --text` compares texts. `internal/doctext` reads a document in a disposable worker (`--internal-doctext`) and returns only a signature; `internal/textprint` holds the normalisation and the keyed signature; `internal/relate/texts.go` compares; `internal/app/reltext.go` runs it. Change `doctext.Version`, `textprint.Scheme` or `relate.TextVersion` when results change, or the journal reuses old signatures. Text and signatures must not reach a report, and signatures are kept only in a journal. Shares are facts, readings are at most `possible`, recognised text is never `proven`, and a text joins a form only by comparison with its first member. Bounds in `texts.go` must stay, and what they leave out must be counted. Fix thresholds before a held-out run, and use a new half to raise anything. See [M6c.1](docs/m6c-1.md).
- `relate --versions` and `--references` rest on `relate.Facts`, which `internal/docfacts` makes from a document inside the doctext worker: keyed hashes of labelled ids and firms, stated versions and dates, order-free sums of letters, page hashes, and what the file stores about its history. `versions.go` forms families and orders them, `refs.go` links ids, `internal/app/relfacts.go` keeps or forgets facts. Order comes only from statements, never from names, file times or length; a contradiction removes it. Several candidates are listed and none is chosen. Ids never reach a report, are kept only with `--keep-ids` and a key outside the journal, and never when `Withheld`; if unsure whether an id is sensitive, withhold it. Results must not depend on the key, so never break a tie by hash. Change `docfacts.Scheme`, `relate.VersionsVersion` or `relate.ReferencesVersion` when results change. All readings are `possible`; the present held-out files have been seen. See [M6c.2](docs/m6c-2.md).
- `relate --pictures` and `--crops` compare pictures. `internal/picprint` decodes and describes one in a disposable worker (`--internal-pictures`); `internal/relate/pictures.go` finds and judges pairs, `looks.go` compares, `places.go` finds one picture in another; `internal/app/relpic.go` is the `relate.Sight` that decodes again on demand and bounds memory. Hashes only suggest a pair. Only a digest of all pixels at full size is `proven`, under the conditions beside `picprint.DigestVersion`. Rasters, marks and views show the picture: keep them in memory only, never in a journal, report or temporary file. A page is never assigned to a revision, and a difference in one place is never called an edit. Only readings that met the 1 % target may be `possible`; `separate-shots` and `same-layout` did not. Reserve memory with `picprint.Need` before a decode, and check it with `evaluation/relate/decoding`. Change `picprint.Scheme`, `DigestVersion` or `relate.PicturesVersion` when results change. The present held-out pictures have been seen. See [M6c.3](docs/m6c-3.md).
- `combine` proposes names from related files. `internal/borrow` decides, and must stay free of files, processes and network; a test enforces that. `policy.go` says what each relation lets cross, `borrow.go` collects it, `weigh.go` compares it with the file's own evidence, `internal/app/combine.go` reads and checks finished reports. Evidence crosses one relation at most, never a file name, and keeps source, relation, strength and `origin` (`internal/evidence/borrowed.go`). A borrowed name is never lent on, never confirms anything, never replaces a well-supported own name and is always for review. Uncertain relations give `-possible-…` names without numbers, dates, people or organisations. References, templates, passages and sidecars lend nothing. `app.partsOf` reads back what `support` writes, so change both together. Change `borrow.Version` when results change. `analyze --reuse-copies` (`internal/app/copies.go`) must give the same names as a run without it. The present held-out files have been seen. See [M6d](docs/m6d.md).
- `collections` (`internal/analyzecmd/collections.go`, `internal/app/collections.go`) groups files from finished reports for review. `internal/collect` holds the rules and must stay free of files, processes and network; a test enforces that. Each kind rests on one kind of relation (`kinds.go`), members are compared with a center only, and no rule joins two kinds. What many files share goes to `Common` and connects nothing. Titles come from the text of members, never from file names or borrowed names. Decisions (`decide.go`) stay apart from what was found and carry a fingerprint of what the person saw. `plan.go` proposes and checks paths; nothing applies a plan, and `Organize` must always give one that `Check` accepts. Change `collect.Version` when results change. The present held-out files have been seen. See [M6e](docs/m6e.md).
- `cmd/client/batch.go` assigns destinations in one ordered step between two concurrent phases. Keep `utils.UniquePath` calls out of workers, or collision suffixes depend on timing again.
- `internal/privacy` enforces HTTP destination policy for AI and Tika. `internal/ai` uses the configured model and provider. Credentials and URLs alone must never authorize cloud processing.
- `internal/report` and `internal/plan` persist private review artifacts. Treat plans as sensitive. See [M0](docs/m0.md) for flags and invariants.

## DevOps

- `Dockerfile` builds the **client** (multi-stage alpine, CGO disabled).
- `server.Dockerfile` builds the **server** for Fly.io.
- `docker-compose.yaml` runs the client; `ollama.docker-compose.yaml` runs Ollama (optionally with NVIDIA GPU — uncomment the `deploy` section).
- `k8s-deployment.yaml` is a legacy relay example that requires M0 authentication, model and ingress changes before use.
- GitHub Actions in `.github/workflows/` publishes images to Docker Hub on version tags.
