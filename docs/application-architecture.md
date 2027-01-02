# Application architecture

Written for: people who work on this program, and those who will build the desktop workspace (M8b).

This is an inventory of what exists, what is wrong with it, and what M8a decided. It was written before the restructuring and updated after it. [M8a](m8a.md) holds the measurements.

## The layers

```
cmd/client, cmd/recovername          two programs, one set of review commands
        │
internal/analyzecmd                  flags, prompts, printed lists, exit status
        │
internal/engine      (new in M8a)    workspace, jobs, configuration, queries, decisions, plans, export, previews
        │
internal/app                         the pipelines: Analyze, Relate, Combine, Collect, Recover, Suggest, Scan
        │
naming  borrow  collect  relate  reason        decisions only: no files, processes or network
evidence                                       shared facts and where they come from
        │
imaging  ocr  vision  vlm  parts  doctext  picprint  salvage  extractors
                                               read untrusted files, in worker processes
        │
tools  utils  resources  filetype              processes, safe paths and writing, free memory
```

A desktop program calls `internal/engine` and nothing below it. It exists as a module of its own in `desktop/`: `bridge` checks and bounds calls, `ui` displays. It can analyse folders and show the results, and stores no decisions yet. See [M8b.3](m8b3.md) for an analysis, [M8b.2b](m8b2b.md) and [M8b.2c](m8b2c.md) for the results, and the [privacy architecture](privacy-architecture.md). The older commands `scan`, `suggest`, `apply` and `undo`, and the copying mode of `cmd/client`, still call `internal/app` or their own code directly. They are finished and frozen, and the desktop program doesn't need them.

## Where each concern lives

| Concern | Package | Boundary |
|---|---|---|
| Command line | `internal/analyzecmd`, `cmd/*` | the only places that parse flags, print or ask |
| Discovery | `internal/walk` | returns paths; follows no links |
| Format | `internal/filetype` | from content; says `unknown` when contents contradict each other |
| Ordinary extraction | `internal/extractors`, `extractors/native` | worker process, 384 MB, 2 MB for each inner file |
| Recognition | `internal/ocr` | pictures prepared in a worker; Tesseract as a program |
| Pictures | `internal/imaging`, `internal/vision`, `internal/vlm` | decoding in workers; models are optional and local |
| Evidence and names | `internal/evidence`, `internal/naming` | pure |
| Relations | `internal/relate`, fed by `parts`, `doctext`, `picprint`, `chunk` | `relate` is pure, the others run in workers |
| Names from related files | `internal/borrow` | pure |
| Collections, decisions, plans | `internal/collect` | pure |
| Previews | `Catalog.Picture`, `Page`, `Text`, `internal/preview` | worker process; a new small JPEG or plain text with its origin, never the original bytes. Only for a local file that is as it was analysed, see [M8b.2c](m8b2c.md) |
| Contained previews | `internal/contain`, `internal/source` | the broker checks the file in memory and hands a restricted worker that memory. Off unless `FILE_REVIEW_CONTAINED=1`, and never replaced by an ordinary reader, see [M8e.2](m8e2.md) |
| Damaged files | `internal/salvage` | worker process, limits for work and for size |
| Export | `internal/app/rescue.go`, `utils.Publish` | new folder only, manifest last |
| An analysis in the window | `desktop/bridge/desk.go`, `progress.go` | takes ids, and paths only from dialogs of the system. One job at a time. Calls `Engine.Scan` like the command line |
| Analyses made before | `internal/engine/library.go` | a list of at most 30 folders, and a look at each that writes nothing. Folders on other computers aren't touched |
| Private journal | `internal/vlm/journal.go` | one user at a time, checksummed lines |
| Copy, apply, undo of the older mode | `cmd/client/batch.go`, `internal/report`, `internal/plan` | M0 guarantees |

## What was wrong

| Finding | Where | Decision |
|---|---|---|
| **The whole review workflow lived in a command.** Scan, resume, filters, pages, decisions and plan were in flag handlers and could only be tested by running commands. | `analyzecmd/collections.go` | Moved to `internal/engine`, with tests. The commands call it. |
| **Four copies of "write the report, then print it".** Each built the complete JSON three times in memory. | `analyze`, `relate`, `combine`, `recover` | One function that writes piece by piece. |
| **A run could only be watched by a callback** and had no identity, state or final result to ask for. | `Tell func(...)` | `engine.Job` |
| **An interrupted scan left no trace** except its journal. | review folder | `job.json` beside the reports |
| **Reports had no reader.** Only `collections` could be reopened. | `internal/app` | `engine.Catalog` |
| **A limit was called damage.** Files too large to unpack, and pictures without a decoder, counted as damaged. | `extractors`, `app/analysis.go` | Separate states, see [M8a](m8a.md) |
| **Three styles of configuration:** `ScanConfig`, one struct for each new pipeline, and flags of the client. | `app/config.go`, `cmd/client` | `engine.Config` for everything new; the old ones stay with the frozen commands. |
| **Environment variables are read in several places.** | `config/env.go`, `cmd/recovername`, `ocr/engine.go` | Left. The engine reads none: Tika, Ollama and the relay aren't reachable from it. |
| **Mistyped commands had side effects.** `client analyse` ran an ordinary copy; `recovername analyse` ended with the status of an incomplete result. | `cmd/*` | An error with status 1 and a suggestion |
| **`apply` accepted any JSON** as a plan without items. | `internal/plan`, `internal/report` | Other forms and newer versions are refused. |
| **PDF lines are assembled three times** (`extractors`, `doctext`, `salvage`). | | `extractors` now uses `salvage` where its own reading fails. `doctext` stays apart: its result is versioned, and stored signatures depend on it. |
| **Office and OpenDocument are parsed three times.** | the same packages | OpenDocument and titles now go through `salvage`. `doctext` stays apart for the same reason. |
| **Limits are enforced in different ways:** memory watch in workers, byte budgets in readers, `--memory` for the relation index, `debug.SetMemoryLimit` in a flag handler. | | Documented in one table below. The call moved from the commands into the engine. |
| **A research script broke `go build ./...`.** | `ai-file-renamer-research` | It is a module of its own now; nothing was deleted. |

**Not changed, and why:** `internal/app` is one large package. Splitting it would touch every pipeline and gain nothing that a user or the desktop program would notice. The frozen naming paths M1 and M2 stay as they are because existing plans depend on them. `escalate` stays an experiment without a place in the engine.

## The engine

| Part | What it offers |
|---|---|
| `Config` | preferences, job settings, places of models, all typed; `Limits` lists what can't be changed |
| `Engine.Check` | which optional parts work here, and at most how much work there is |
| `Workspace` | one private folder with reports, journal, decisions, plan and `job.json` |
| `Engine.Survey`, `Look`, `Abilities`, `Readers` | before the start: number and size of files, what a folder is, what is possible here, and which processes open files. No file is opened |
| `Library`, `Workspace.Glance`, `Engine.Resumption` | earlier analyses, and what going on would mean |
| `Engine.Scan`, `Job` | analysis, relations, names from related files and collections, as one job with states, progress and cancellation |
| `Catalog` | files, copies, versions, collections, members, evidence: filtered, sorted, searched, in pages |
| `Catalog.Kins`, `Related`, `Link`, `CopyGroup` | relations of one file by kind, one relation with evidence and limits, one group of equal files, all in pages. They sort what `relate` found and judge nothing |
| `Workspace.OpenReview`, `Review` | `Decide`, `Merge`, `Reset`: decisions of a person, kept at once; two programs lose nothing of each other |
| `PreparePlan`, `CheckPlan` | a proposed order; nothing applies it |
| `PreviewRecovery`, `Approve`, `Export`, `Artifacts` | parts of damaged files; export needs an `Approval` that names each part and a new folder |
| `Catalog.Picture`, `Catalog.Text`, `Engine.Surviving` | small pictures, plain text and surviving parts of one file, made in worker processes |
| `Engine.Device`, `Engine.Parts` | processors and free memory; which optional parts are installed |

### States of a job

`pending → preparing → running → completed | completed-with-warnings | failed | cancelled`, with `cancelling` in between. A job whose process died is `interrupted` when its workspace is opened again: its record says that it runs, and nobody holds its lock. A look only shares the lock, so that two looks don't take each other for a job.

Reports of a scan that runs are in `unfinished/`. They are put in place together at its end.

**There is no pause.** A cancelled or interrupted scan is resumed by starting it again: recognition, labels, descriptions, looks inside files and signatures come from the journal. Opening and hashing files is done again, because files may have changed. Without recognition, labels and descriptions that is nearly all the work, so going on then takes as long as a new scan.

### Eight kinds of actions

| Action | Who can start it |
|---|---|
| Read-only analysis | any call |
| Writing reports | `Scan`, into the workspace only |
| Updating the journal | `Scan`, into the workspace only |
| Recording decisions | `Decide`, `Merge`, `Reset` |
| Exporting parts | `Export`, with an `Approval` |
| Preparing a plan | `PreparePlan` |
| Applying a plan | **nobody**; it doesn't exist (M8d) |
| Renaming or changing sources | **nobody** in the engine |

The last two are missing from the interface, not merely refused. A test lists every file operation that the engine may use. `os.Rename` and `os.Remove` appear only for its own reports.

**One step never leads to another.** Accepting a collection deletes nothing. Preparing a plan applies nothing. A preview of recovered parts writes nothing. Cancelling replaces no report.

## Limits and actual memory

| Limit | Value | Covers |
|---|---|---|
| Worker process | 384 MB of Go memory, checked by itself | parser, pictures, text, salvage |
| Inner file of a document | 2 MB read, 12 MB for one document | ordinary extraction |
| `Memory` of a scan | 512 MB by default | what `relate` keeps of files and its indexes |
| Garbage collection limit | `Memory` + 256 MB | the main process, as a target and not a guarantee |
| `KeepFree` | 4,096 MB | memory left to other programs before a model starts |

**The configured number isn't the size of the process.** Reports in memory, buffers, up to 32 workers and external programs (Tesseract, the model server) come on top. Measured for a complete `collections scan` of 979 files, all processes together:

| Workers | Program alone | With all workers | Processes |
|---:|---:|---:|---:|
| 4 | 158 MB | 663 MB | 9 |
| 12 | 359 MB | 1,211 MB | 25 |

If less is free than a scan asks for, `relate` lowers its limit down to 64 MB and says so in the report (`memory.askedMb`). Its findings stay the same unless it reports itself as incomplete.

Plan with about 150 MB for each worker. The 384 MB of a worker are a ceiling for hostile files, not the usual size.

## Settings

| Kind | Where | Example |
|---|---|---|
| Preferences of a person | `Config.Preferences` | profile, goal, languages, workers, memory left free |
| Settings of one job | `Config.Job` | time budget, reading damaged files, required parts |
| Available models | `Models` | folders of the picture models, a second recognition program |
| What the computer offers | `Engine.Device`, `Engine.Parts` | free memory, installed parts |
| Safety | `Limits()` | no network, sources are read only. **Can't be set** |
| Authorised actions | arguments of a call | `Approval` for an export, `Replace` for reports. **Never stored** |
| Experiments | `Config.Experiments` | transactions, identifying titles; off |

A missing model is never replaced by another service and never downloaded. A wrong value is a `SettingError` that names the setting. Defaults are those of the commands.

## Reports and formats

| File | Form | Written by | Shareable |
|---|---|---|---|
| `names.json` | `analysis-1` | `analyze`, `collections scan` | no: paths and titles |
| `relations.json` | `relations-1` | `relate`, `collections scan` | no: paths. Ids and signatures are left out |
| `combined.json` | `combination-1`, or the compact `combination-2` | `combine`, `collections scan` | no |
| `collections.json` | `collections-1` | `collections scan`, `build` | no |
| `decisions.json` | `collection-decisions-1` | review | no |
| `plan.json` | `organization-1` | `collections plan` | no |
| `job.json` | `job-1` | the engine | no: holds the chosen folders |
| report of `recover` | `recovered-1` | `recover` | no |
| `manifest.json` | `recovered-manifest-1` | `recover --output` | no |
| `rename-plan.json` | version 1 | `scan` | no |
| report of the copying program | none | `cmd/client --report` | no |
| `journal` | lines with a checksum, each with the versions of its rules | the engine | **never:** text, signatures and answers of models |

All files are readable by their owner only.

**Compatibility**

- Reports of M5c to M7c are read as before. A folder without `job.json` opens normally.
- **Every reader checks the form first** and refuses what it doesn't know, naming the form that it expected. Nothing is guessed or converted.
- **`combination-2` is new.** It holds the same facts and lists an offer that many files share only once. `combine` still writes `combination-1`, and `--compact` asks for the new one. The workspace uses the new one, so **M7 programs can't rebuild a folder that M8a scanned.** They can still list its collections. To go back, scan again.
- **To migrate, build again.** `collections build` makes new collections from existing reports in seconds. Decisions carry a fingerprint of what the person saw. If a collection changed, its decision is kept, marked as stale and no longer counts.
- `analysis-1` has one new optional field, `notRead`. Files that were only too large no longer have `damage`.

**When you change a form:** a new optional field keeps the number. A changed meaning or a removed field needs a new one, and the reader has to refuse or handle both.

## Build and test

```sh
go build ./... && go vet ./... && go mod verify
go test ./...                              # needs nothing installed
go test -race ./internal/... ./cmd/...
go test -C workers/vision ./...
go run honnef.co/go/tools/cmd/staticcheck@2026.2.2 ./cmd/... ./internal/...
python3 -m unittest discover -p 'test_*.py'   # in each folder of evaluation/
```

| Check | Needed for a merge |
|---|---|
| gofmt, vet, build, tests on Linux and Windows, staticcheck | yes, in CI |
| `go vet` for macOS | yes, in CI; it compiles and runs nothing |
| race detector | before a release |
| `govulncheck ./...` | before a release; it asks vuln.go.dev about the module names |
| `gosec` | optional and noisy. M8a got 163 findings. Those about commands, ignored errors, random numbers and path tracing were read and are no faults; the 81 about number conversions and 45 about opening a chosen path were not read one by one |

Tools must be built with the Go version of this project. Older builds of staticcheck and gosec stop with an error, which isn't a result.
