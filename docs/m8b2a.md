# M8b.1v and M8b.2a: the desktop program on Windows, and the relationship explorer

Written for: the owner of the project, who decides how it goes on, and people who work on it.

**Verdict: CONDITIONAL GO for Wails v3.** The window ran on Windows, is fast with 100,000 files, leaks no memory and leaves no process behind. Two gates stay open, and both need the owner:

1. **Microsoft's WebView2 connects to the internet by itself.** From the second start on, its browser process contacts a Microsoft address a few seconds after the start. The page and the Go program don't. No tested switch prevents it. See [Network](#network).
2. **Nobody has used it with a screen reader.** Automated checks say what is offered to one, not how it sounds.

Neither is a reason to leave Wails now: the first concerns WebView2, which other Windows shells such as Tauri use as well.

The explorer for equal and related files is built, read-only and tested. Everything was measured with made-up reviews.

## Phase A: validation

### How Windows was tested

Windows 11 Pro, build 26300, WebView2 159.0.4402.78, Core i7-12700K, 64 GB, scale 125 %. The program ran for real, started from WSL. After the first runs disturbed other work, all runs used an invisible Windows desktop (`desktop/native/quiet`). It has a real window, a real WebView2 and real painting, but no screen and no keyboard.

| Gate | Result |
|---|---|
| Start, WebView2, normal end | pass, exit status 0 |
| Native folder dialog | opens, cancels, chooses |
| Folder without a review, broken `names.json` | refused with an explanation |
| Reviews with 0, 32, 10,000 and 100,000 files | open |
| Search, sort, selection, pages, "Go to" | pass, through UI Automation |
| Six reviews one after the other | pass |
| Two windows, started together or 8 s apart | both run and end normally |
| Processes left after the end | none of 7 |
| Reports unchanged | contents identical after all runs. One check failed once, [see below](#what-is-not-known) |
| Connections of our program, listeners, UDP | none |
| Connections of WebView2 | **one to Microsoft**, [see below](#network) |
| Bridge tests, run on Windows | pass. `TestReview` stops where it makes a symbolic link, which needs a right that the account lacks |
| Visible desktop | early runs only, with the page of M8b.1 |
| Real keyboard, focus in front, zoom, high contrast | **open** |
| Narrator or NVDA | **open** |

### Where the time goes

The measurement build stamps each stage: event, call, arrival in Go, engine, answer, React commit, and the first task after the next frame. It is a program of its own (build tag `measure`). A release contains none of it, and a test checks that. Results hold numbers and names of steps, and no name, path or text of a review.

**The 573–646 ms of M8b.1 were not the program.** The same search in the same old page on Linux took 27 ms (median) after the call, plus 100 ms of deliberate waiting for more letters. What remains is the earlier probe, which walked the whole accessibility tree to find the result. This follows by elimination; the old probe was not measured by itself.

Milliseconds from sending the query to the visible result, median / slowest. The target was 200.

| | Windows 10,000 | Windows 100,000 | Linux 100,000 |
|---|---:|---:|---:|
| Search (24) | 8 / 14 | 17 / 25 | 26 / 35 |
| Six letters typed quickly (8) | 10 / 11 | 19 / 21 | 34 / 52 |
| Sort (16) | 14 / 28 | 32 / **115** | 67 / **115** |
| Filter (15) | 14 / 27 | 17 / 65 | 25 / 52 |
| Next page (16) | 14 / 27 | 32 / 38 | 48 / 67 |
| Select a file (16) | 14 / 29 | 15 / 24 | 17 / 33 |
| Select the file with most relations (8) | 19 / 21 | 16 / 23 | 20 / 22 |
| Open one relation (8) | 14 / 15 | 10 / 16 | 15 / 19 |
| Jump within its relations (12) | 15 / 15 | 15 / 16 | 15 / 22 |
| File → relation → file (12) | 14 / 17 | 11 / 19 | 11 / 17 |
| Page of duplicate groups (12) | 14 / 15 | 15 / 29 | 29 / 35 |
| Open a group (12) | 13 / 15 | 14 / 15 | 16 / 35 |
| Jump within its members (12) | 13 / 15 | 14 / 15 | 17 / 37 |
| **Open the review, until rows are visible** | 206 | 1,872 | 2,084 |

In brackets: number of repeats. Search adds 100–116 ms of waiting for further letters. The window is ready about 0.4 s after the start of the program.

Stages of a search on Windows with 100,000 files, median: on the way to Go 1.7 ms, binding 0.1, **engine 9.1**, writing the answer under 0.1, way back 1.4, React 0.7, painting 1.4. The engine is the largest part, because it filters and sorts 100,000 rows each time. It is far inside the target, so nothing was optimised.

The events are made by the page. The time from a real key to the event is not included.

### Memory

Reviews with 100,000 files and all reports. MB, sum of all processes (7 on Windows, 5 on Linux).

| | Windows private | of it our process | Go heap | Linux PSS | Linux RSS |
|---|---:|---:|---:|---:|---:|
| Started, nothing open | 230 | 61 | 5 | 444 | 636 |
| Open | 518 | 302 | 231 | 720 | 913 |
| After 8 searches | 544 | 305 | 235 | 747 | 940 |
| Closed | 305 | 66 | 3 | 503 | 696 |
| Closed for the 12th time | 334 | 66 | 3 | 504 | 697 |

With `names.json` alone, 100,000 files take 327 MB open on Windows.

- **The 832–840 MiB of M8b.1 counted shared memory several times.** With the full review, RSS says 913 MB and PSS 720 MB.
- **Retained, now fixed:** Go kept about 410 MB after closing until it happened to need memory. In a window that waits for a person, that can be never. Opening and closing now give unused memory back. Before the change, a closed review still took 682 MB on Windows, and an open one 669 MB instead of 518.
- **Shared and fixed:** WebView2 and our program take about 230 MB before anything is open.
- **Temporary:** WebView2 grows with use and stops growing. Over 60 openings it went from 270 to 349 MB after 20 and stayed at 345–350 MB until the end.
- **No leak was found.** Our process is the same size after 1 and after 60 openings.

### Large reviews

`internal/engine/enginetest` writes them. File records and measured relations are made up; groups of copies, borrowed names and collections are made by the real code from these records. The mix follows a review of 330 real files. Each review also has one group of equal files and one file with relations that take 1 % of all files each.

| | 10,000 files | 100,000 files |
|---|---:|---:|
| Size, and time to generate | 25 MB, 1 s | 253 MB, 9 s |
| `names` / `relations` / `combined` / `collections` | 9 / 4 / 7 / 5 MB | 94 / 43 / 67 / 50 MB |
| Groups of equal files, largest | 491, 100 files | 4,901, 1,000 files |
| Relations, most for one file | 4,019, 99 | 40,199, 999 |
| Version families, collections | 392, 2,549 | 3,920, 25,481 |

They hold borrowed names, several proposals, damage, incomplete reading, and names with markup and other scripts. Opening takes four times as long as `names.json` alone (1.9 against 0.5 s), because four reports are read and linked. Queries cost about the same. Real reviews can differ: texts are shorter here than in reports about long documents.

### Accessibility

| Problem | Now |
|---|---|
| A far page needed up to 2,000 presses of Next | "Go to" takes a result number and puts the focus on that row |
| Next lost the focus when a page loaded or the list ended | the button keeps it |
| A table of 50 rows didn't say that it is part of 100,000 | `aria-rowcount` and `aria-rowindex` |
| Going back lost the place | the focus returns to the control that was used, also after Escape |

It stays an ordinary table with headers, and sorting is announced. Arrow keys move between rows, Right enters the details and Escape leaves them. On Windows, UI Automation sees table, buttons, headings and results. Focus was tested in Chromium only, because a window that is never in front has none.

### Network

| Who | What |
|---|---|
| Our program | no connection, no listener |
| The page | Chromium's own log lists only `wails.localhost`, answered inside the program |
| WebView2, network service | tries port 80 of this computer (`::1`) once, for that same name |
| WebView2, browser process | HTTPS to `40.97.*`, `40.104.*` or `52.96.*`, addresses that Microsoft uses for its 365 services |

The last one comes 4 to 6 seconds after the start, without a folder being open. It didn't occur in four first starts with an empty profile, watched for 35 seconds, and occurred in every observed later start. It bypasses Chromium's network code. Microsoft's sign-in library `oneauth.dll` is loaded in that process and **may** be the cause; that is not proven. The content is encrypted and unknown. The program gives WebView2 nothing of a review except the page that it displays.

Tried without effect: switching off background traffic, component updates and sync, and four features around sign-in. Microsoft [advises against such switches](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/webview-features-flags) in finished programs, so none was kept.

**Decision for the owner:** accept it and say so to users; block `msedgewebview2.exe` in the firewall, which also affects other programs; or test a new, temporary profile for each start. The last might avoid it, but rests on behaviour that Microsoft doesn't promise. Until then, don't call the desktop program "offline".

## Phase B: relationship explorer

### Equal files

**Exact duplicates** lists the groups with the number of files, their sizes and how many have a name from their own evidence. A group shows its members in pages of 25, and each leads to its details.

Three amounts are kept apart: all files together; all but one, called arithmetic and not space that is safe to free; and what is stored more than once, if the scan recorded that. Hard links are taken into account, and "unknown" is said where nothing was recorded. No text calls a file needless or suggests deleting one.

### Related files

The details of a file list its links as **equal**, **probable copies**, **part of or containing**, **similar** and **related**. This only sorts what `relate` found. One that settles nothing is never called a copy or a part.

Each link opens with both files, the evidence, what was compared or only stated, the reasons, conflicts and "What this does not show". What was found and what it suggests are two statements, each with the word from the report: proven, likely, possible or insufficient. There is no score.

**A borrowed name always shows its source and the relation that carried it,** and both can be opened. It also says what crossed, what was left out, and whether the relation was verified.

### Getting around

File → relation → file works to any depth, and the last 50 steps are kept. Back or Escape returns to the same page and control. Files and duplicates keep their own place when the view changes.

### How it is built

| Part | Task |
|---|---|
| `internal/engine/related.go` | `Kins`, `Related`, `Link`, `CopyGroup`: pages over an index built when the review opens |
| `desktop/bridge/review.go` | `Duplicates`, `Copies`, `Related`, `Link`, `Inspect`: checks and bounds only |
| `desktop/ui/details.tsx`, `parts.tsx`, `state.ts` | display, steps back, late answers |

Limits: 100 entries a page, 200 bytes for an id, 4 MB for an answer, 20 borrowed names, 50 steps of versions, 200 pieces of evidence. The largest answer in the browser test was 15.5 KB, with a group of 2,000 files and a file with 1,499 relations.

- No method takes a path. Ids are looked up in the open review only.
- Each call carries the number of its review. Answers for an earlier one are refused in Go and dropped in the page.
- Names and texts are inserted as text, and control and direction characters are made visible.
- Nothing is drawn from a document. The content policy is unchanged.

## Checks

| Check | Result |
|---|---|
| `go build`, `go vet`, `go test ./...`, staticcheck, `gofmt` | pass |
| `go vet` for Windows, build for macOS | pass |
| Race detection: engine, collect, borrow, relate, bridge | pass |
| `workers/vision` | pass |
| Desktop tests and vet, release and measurement build | pass |
| TypeScript, production build, 6 state tests | pass |
| Browser: hostile texts, late answers (`npm run smoke`) | pass |
| Browser with the real bridge: steps, focus, large groups, fast changes, switching (`npm run explore`) | pass |
| `go mod verify`; govulncheck for the root, desktop and desktop on Windows; `npm audit` | pass, nothing known |
| Native Windows check | pass, except the WebView2 connection |

## What is not known

- **How it works with a screen reader, a real keyboard and a real screen.**
- **What WebView2 sends to Microsoft.**
- **Why "reports unchanged" failed once** in seven runs of the check. (Explained in [M8b.2b](m8b2b.md#the-failed-reports-unchanged-check): the listing was old, and no report changed.) The version of the script at that time didn't name the difference. Afterwards all reports were identical to newly generated ones, and no file had been written after the run began. It didn't recur in three more runs.
- Links and reparse points that are exchanged on Windows while a review opens.
- macOS, which was only compiled, and a Linux desktop with a screen. Linux ran in Xvfb under WSL.
- Real private reviews. None was used.

Deviations from the task: physical input was not measured, and the native checks ran on an invisible desktop at the owner's request.

## Repeat it

From `desktop`, with Go, Node 24 or newer and `npm ci`:

```sh
npm run build && npm test
npx playwright install chromium     # or CHROME=/path/to/chrome before the next line
npm run smoke && npm run explore
go test ./bridge                    # more in docs/m8b1.md
go run ./fixture -out /tmp/full-100000 -files 100000   # largest group and most relations: 1 % each
ENGINE_SCALE=/tmp/full-100000 go test -C .. ./internal/engine -run TestMeasureCatalog -v
```

Measurements on Windows, in PowerShell from `desktop` after `npm run build:measure`. Nothing appears on the screen:

```powershell
go build -o quiet.exe ./native/quiet
go build -tags production,measure -ldflags="-H windowsgui" -o FileReview-measure.exe .
go run ./fixture -out $env:TEMP\full-10000 -files 10000
.\quiet.exe powershell -ExecutionPolicy Bypass -File native\measure.ps1 $PWD\FileReview-measure.exe times $env:TEMP\times.json $env:TEMP\full-10000 f0000100
python native\summary.py $env:TEMP\times.json
```

`memory`, `cycles` and `many` instead of `times` measure memory. `native\check.ps1` is the functional check and `native\network.ps1` lists connections. The small and names-only reviews come from `TestMeasure`, see [M8b.1](m8b1.md#reproducible-measurements). On Linux, build with `-tags production,purego,measure` and set the same four variables as `measure.ps1`.

## Checklist for the owner

Build as in [M8b.1](m8b1.md#run-and-reproduce), or use `desktop/FileReview.exe` in the working folder. Make a review with `go run ./fixture`:

- [ ] **Narrator or NVDA:** open a review, search, sort, page, "Go to" 7777. Are count, range, sort direction and row announced, and only once?
- [ ] Open a file, a relation, the other file, and go back with Escape. Is it clear each time where you are?
- [ ] **Keyboard only:** can everything be reached, and is the focus always visible?
- [ ] 200 % zoom, high contrast, narrow window: is anything cut off?
- [ ] **Exact duplicates:** does any wording sound like advice to delete?
- [ ] A borrowed name: is it clear where it comes from and how sure it is?
- [ ] Scroll and type fast with 100,000 files. Does anything stutter?
- [ ] **Decide about the WebView2 connection.**

## Proposal for M8b.2b

Only after the two open gates. Still read-only, and without new analysis:

1. **Versions:** families with their stated order, or a clear "no order", from `Families` and `Family`.
2. **Collections:** groups, members, reasons and doubts from `Collections` and `Members`, without decisions.
3. **Overview:** counts of files, damage, incomplete reading and open questions from `Facets`, each leading to a filtered list.
4. **WebView2 profile:** carry out the owner's decision, and say in the window what connects.

Done when hostile samples show nothing active, 100,000 files stay under 200 ms, and a person has used it with a screen reader. Pictures wait for M8b.2c, because they need worker processes started from the window. Scanning, decisions, export and plans stay in their later steps.
