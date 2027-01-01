# M8b.2b: overview, versions and collections

Written for: the owner of the project, who decides how it goes on, and people who work on it.

**Result: done, and ready for the next step.** The window now opens with an overview, and shows version families and collections. It is still read-only. No check found a changed file. Every action took less than 200 ms with 100,000 files.

Open, and only a person can close them: screen reader, physical keyboard, high contrast and zoom on a real screen. WebView2's connection to Microsoft is accepted for internal prototypes only, see the [privacy architecture](privacy-architecture.md).

## What is new

### Overview

Cards with numbers from the reports: what was read, names, exact duplicates, related files and versions, collections, what is missing, types. Each says how its numbers came about: recorded, measured or inferred. Every number leads to exactly the files or groups that it counts; a test presses all of them and compares.

Kept apart on purpose:

- **Coverage is not accuracy.** "88 % have a proposed name" is followed by "That says how many have one, not how many are right."
- **Damaged, unreadable and incompletely read** are three numbers with three explanations.
- **Equal files and space:** the sum of all copies but one is called arithmetic. Neither amount is called safe to free.
- A review without relations or collections says "Unknown" and not 0.

### Versions

A list of families with title, size, stated order and conflicts. A family shows its documents with path, proposed name, what each one states, and the relation that connects it.

Only a complete and consistent order gives numbered places. Otherwise the list says that it is in no order and that the first is not the oldest. "What the order rests on" names the statement behind each step. Dates of files, names and lengths are named as not used. If a report calls an order complete and its statements run in a circle, none is shown.

### Collections

A list with title, reason, strength, size, doubts and decision. Groups that other views show better (equal files, versions) are left out at first and can be chosen. An untitled group is recognised by the name of one file.

Each collection starts with who says so: proposed by the program and confirmed by nobody, or accepted, rejected or made by a person. It adds that this doesn't say where files should be stored. Then follow the reason, what that doesn't prove, evidence, contradictions, unclear members and the members with their relations.

A file lists all its collections, and "Fits several, joined none" where nothing decided.

### Getting around

- **Back** (button or Alt+←) undoes what a link changed: search, filter, page, open details, scrolling and focus.
- Visiting a view by its tab leaves it as it was.
- "Only members of …" above the file table says why the list is short, and "Show all" removes it.
- **Larger text works again.** Wails turns the browser's keys off. Ctrl and + − 0 now change it from 80 to 300 %, as does Ctrl with the wheel.

## The failed "reports unchanged" check

**Explained: no report was changed.** The script compared two listings of a folder. Windows keeps a second copy of times and sizes in the folder above a file, and brings it up to date only when somebody opens the file. The reviews had just been copied, so the first listing held times that were 3 to 10 ms old.

It was reproduced 5 of 5 times with a script that only lists, reads and lists again, **without File review running**.

`internal/engine/enginetest/snapshot.go` replaces the listings. It asks each open file for its data, compares checksums, and names path, kind of change (added, removed, content, metadata, replaced) and the stage after which it was seen. What still changes before the program starts is reported as preparation.

| Read-only check | Result |
|---|---|
| Open, ask everything, switch, close, four rounds, with real source files beside | unchanged, Linux and Windows |
| 150 reviews with damaged or contradictory reports in each test run, 2,800 more once | none crashed the bridge or changed a file. More than half opened, the others were refused |
| The real window on Windows, after each of three stages | unchanged |
| Windows paths in reports: network, device, stream, reserved names, 40,000 characters | stay text |
| Junctions in place of a folder or report, Windows | refused |
| Symbolic links | refused on Linux. **Not tested on Windows,** as the account may not make them |

Not covered: alternate data streams of NTFS and the time of the last access, which reading changes.

## Speed

Windows 11, WebView2 159, Core i7-12700K, scale 125 %, invisible desktop. Milliseconds from the event in the page to the painted result, median / slowest. Typing includes 100 ms of deliberate waiting for more letters.

| | 10,000 files | 100,000 files |
|---|---:|---:|
| Open a review, until the overview is visible | 313 | 2,224 |
| First look at Files / Versions / Collections | 26 / 22 / 15 | 33 / 17 / 14 |
| Search files | 118 / 127 | 126 / 138 |
| Search families | 118 / 126 | 119 / 125 |
| Search collections | 121 / 132 | 144 / **175** |
| Sort files | 14 / 28 | 34 / 98 |
| Filter or sort families | 15 / 16 | 14 / 16 |
| Filter or sort collections | 15 / 24 | 14 / 29 |
| Open the largest family (100 / 1,000 documents) | 17 / 23 | 16 / 23 |
| Open a large collection | 15 / 20 | 17 / 22 |
| Jump within its members | 14 / 20 | 15 / 25 |
| From a number of the overview to its list | 20 / 27 | 15 / 28 |
| Family → its files, and back | 18 / 23, 12 / 15 | 20 / 22, 12 / 13 |
| Change the view | 9 / 20 | 9 / 20 |

8 to 25 repeats each. The time from a physical key to the event is not included.

Memory in MB, private, all 7 processes:

| | 10,000 | 100,000 |
|---|---:|---:|
| Started | 229 | 231 |
| Open | 289 | 517 |
| After 50 / 100 / 150 views | 425 / 430 / 420 | 662 / 672 / 643 |
| Closed | 394 | 410 |

It grows while the views are first drawn and then stops. After closing, our process is back at 62 to 68 MB; the rest is WebView2.

The made-up reviews have 482 and 4,847 groups of equal files, 386 and 3,878 families, 2,503 and 25,201 collections. The largest family has 1 % of all files.

## Accessibility

In the colours of a contrast theme the chosen row could not be seen. It now has a frame, and a test.

axe-core checks 13 states of the window in Chromium against the WCAG 2.2 A and AA rules that a program can judge. It found nothing. Also tested there: working by keyboard alone, focus after each step, a window of 640 × 400, and 200 % text with a file open.

**This is no acceptance.** It doesn't say how the window sounds or looks to a person.

## How it is built

| Part | Task |
|---|---|
| `internal/engine/overview.go` | counts, families, their order, collections; pages over what the catalog holds |
| `desktop/bridge/review.go` | six new methods with the old limits. A crash on a contradictory report becomes a refusal |
| `desktop/ui/overview.tsx`, `lists.tsx`, `table.tsx`, `details.tsx` | display |
| `desktop/ui/state.ts` | what each view is asked for, and the way back |
| `desktop/ui/harness.mjs`, `views.mjs` | tests with the real bridge |
| `desktop/native/offline` | runs the program without network rights, for tests |

Decided without asking, as each can be undone:

- The overview comes first, and not the file table.
- Collections hides equal files and versions at first. Otherwise a third of the list would repeat other views.
- WebView2's profile moved to the local part of the Windows profile, its menu is off and all permissions are refused.
- `axe-core` was added for tests only. It isn't part of the program.

No command of the command line changed.

## Checks

| Check | Result |
|---|---|
| Root: build, `go vet` (also for Windows), `go test ./...`, staticcheck, `gofmt`, build for macOS | pass |
| Race detection: engine, collect, borrow, relate, tools, preview, salvage, bridge | pass |
| `workers/vision` | pass |
| Desktop: tests, vet and staticcheck for Linux and Windows, release and measurement build | pass |
| TypeScript, production build, 10 tests of the page's state | pass |
| Browser: hostile texts and late answers (`smoke`), real bridge (`explore`: two scripts) | pass |
| Bridge tests on Windows itself | pass, two skipped where they need symbolic links |
| Window on Windows (`check.ps1`, all seven reviews) | pass, with WebView2's known connection and one finding, see below |
| The same program without network rights | pass, all 7 processes inside |
| `go mod verify`, govulncheck for root, desktop and desktop on Windows, `npm audit` | pass, nothing known |

**WebView2's helpers can stay listed after the end.** Our own process always ended at once. The six helper processes of WebView2 were mostly gone after 0.2 to 0.9 s, but in about one run of five they stayed for 2 to more than 30 s. Looked at more closely, the main one had already ended and only waited for Windows to clear it away. One helper (graphics or crash handler) was idle and hadn't ended yet.

- It happens more often after the program file was replaced, but not only then. The computer was also busy with other programs and the virus scanner. **The cause is not known for certain.**
- **Nothing suffers from it, as far as tested:** opening again at once worked in five of five tries (0.6 to 0.8 s), also with a second window beside it (`native/again.ps1`).
- Tying the helpers to our process would end them at once. But two open windows share them, and closing one would break the other. So nothing was changed.

## Repeat it

From `desktop`:

```sh
npm ci && npm run build && npm test
npm run smoke && npm run explore                # CHROME=/path/to/chrome if Playwright has none
go test ./bridge
GOOS=windows go build -tags production -ldflags="-H windowsgui" -o FileReview.exe .
```

Programs for the checks on Windows, all in one folder:

```sh
npm run build:measure
for x in quiet offline; do GOOS=windows go build -o $x.exe ./native/$x; done
GOOS=windows go build -o fixture.exe ./fixture
GOOS=windows go build -tags production,measure -ldflags="-H windowsgui" -o FileReview-measure.exe .
```

```powershell
.\fixture.exe -files 10000 -family 100 -out reviews\full-10000
.\fixture.exe -files 100000 -out reviews\full-100000
.\quiet.exe powershell -ExecutionPolicy Bypass -File native\measure.ps1 $PWD\FileReview-measure.exe times $PWD\t.json $PWD\reviews\full-10000 f0000100
.\quiet.exe powershell -ExecutionPolicy Bypass -File native\check.ps1 -Exe $PWD\FileReview.exe -Fixture $PWD\fixture.exe -Reviews $PWD\reviews -Explore
```

Use `f0001000` for the large review, and `memory` instead of `times` for memory. Without `-Explore` the check opens the other reviews, see [M8b.1](m8b1.md#reproducible-measurements).

## Checklist for the owner

With `desktop/FileReview.exe` and a made-up review:

- [ ] **Screen reader:** does the overview make sense when it is read aloud? Is each new view announced once?
- [ ] **Keyboard only:** overview → number → file → relation → back to the overview. Is the focus always visible?
- [ ] **Ctrl and + to 200 %, and high contrast:** is anything cut off or invisible?
- [ ] **Overview:** does any number promise more than it says?
- [ ] **Versions:** is it clear when there is no order?
- [ ] **Collections:** is it clear that these are suggestions, and who decided?
- [ ] **Back:** does it lead where you expect?

## Proposal for M8b.2c

Done since, see [M8b.2c](m8b2c.md).

Looking into files, still read-only. In this order:

1. **Workers in the window program.** The engine starts its parsers by calling its own program again. Show that this works in a program without a console, that cancelling and closing end them, and that memory and time are limited on Windows too, where only a timeout exists today.
2. **Pictures.** Ids only, never a path. A worker decodes and draws a new, small picture; the original bytes never reach the page. The file is checked against the report first.
3. **Text.** Shown as plain text, and always with what it is: extracted, recognised, recovered, cut off or not verifiable.
4. **Pages of PDF files,** only as pictures and only if `pdftoppm` is installed. Otherwise say so.

A preview is the first time that the window opens a source file. So it is asked for, not automatic, and network paths are refused before anything touches them.

Done when a collection of hostile files shows nothing active and leaves no process behind.
