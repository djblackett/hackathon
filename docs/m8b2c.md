# M8b.2c: looking into files

Written for: the owner of the project, who decides how it goes on, and people who work on it.

**Result: done, with one gap on Windows.** File review can now show pictures, text and PDF pages. It opens a file only when a person asks, in a separate process, and changes nothing. PDF pages need the program `pdftoppm`, which is not installed on the owner's Windows. There the window says so, and shows the text of a PDF instead.

Open, and only a person can close them: screen reader, physical keyboard, high contrast and zoom on a real screen. They were **not** tested by a person in this step either.

## What is new

In the details of a file, above the evidence: **Show picture**, **Show text**, **Show page**. The same button hides it again. "Show one for each file I open" is off at first and is forgotten when the review is closed.

| Shown | What it is | What the window says with it |
|---|---|---|
| Picture | a new picture of at most 1,024 pixels | size of the original, number of pictures in the file, what is missing. "All of it could be read" is followed by "That does not prove that it is undamaged" |
| Page of a PDF | a picture, drawn by Poppler | page number, missing fonts can change the look. If the renderer reports faults or the file is damaged: incomplete |
| Contents of a text file | its characters, also for HTML and SVG | nothing is run |
| Text from a document | what Word, OpenDocument or RTF files store | layout, pictures and notes may be missing |
| Text layer of a PDF | what the PDF stores | an earlier recognition may have written it, with mistakes |
| Fragments of a damaged file | single parts that could still be read | this is not the document; breaks off, replaced later, letters guessed |
| Recognised by the scan (OCR) | taken from the report, if the scan kept it | any word can be wrong |

Every preview also says how the file was compared with the analysis: by its whole contents, or only by size above 256 MB. "Incomplete" stands before the picture or text, never after it.

There is no preview for sound, video and archives.

## Is it safe?

| Question | Answer |
|---|---|
| Can the page ask for any file? | No. It sends ids of the open review |
| Can a report make the program open something else? | Network paths, devices, streams and reserved names are refused before Windows is asked. So are links on the way, files that are only in a cloud, and every file whose size or checksum differs from the report. A drive letter that stands for a network drive is allowed |
| Can a file run something in the window? | Nothing of it gets there except newly drawn pixels and plain text |
| What if a file changes while it is read? | It isn't shown. A program that exchanges it on purpose and sets the time back could deceive this check |
| What if a file makes the reader crash, hang or eat memory? | The reader ends, the window goes on and says so |
| Is a worker left behind? | No: not after a preview, after closing, or after the program was killed |
| Is a source file changed? | No, by checksum, size and time before and after all previews |

**This is no sandbox.** A worker has all rights of the user. If a file takes over a reader through a fault in it, it can do what the user can. Separate processes and limits only keep crashes, hangs and memory away from the window. The risk is greatest for `pdftoppm`, which is written in C++; the other readers are written in Go. Use files you would also open otherwise, until the workers are contained in M8e.

### Hostile files

26 made-up files, in every test run on Linux and Windows: empty, cut off, scrambled, with a wrong ending, pictures that claim 60,000 × 60,000 pixels, a Word file that unpacks to 300 MB, 200,000 nested marks, references in a circle, scripts in HTML, SVG and PDF, a page of 9,000,000 points, piled-up and direction-changing characters. Each ended within about 0.2 s with a reason or a harmless result.

Also tested: a renderer that hangs, crashes, floods, lies about its size or sends HTML; files that are changed, removed, or replaced by a folder or link; 200 previews at once (one worker at a time); walking through 40 files; closing and killing the program during a preview.

## Decisions

Made without asking, as they can be changed later.

1. **The program is its own worker.** Measured on Windows, each started by turns 20 times:

   | | FileReview.exe again | a separate program |
   |---|---:|---:|
   | Start and first small picture | 32 ms | 30 ms |
   | Most memory | 25 MB | 28 MB |
   | Loaded libraries | 31 | 10 |
   | End | 7 ms | 4 ms |

   2 ms don't justify a second file that has to be shipped, signed and kept at the same version. The worker starts before anything of the window does. M8e may decide otherwise if a sandbox needs it; `engine.WorkerMain` is the only thing to move.
2. **Windows ends workers through a job object.** It holds the worker and all that it starts, and ends them when our program ends in any way. It also limits memory to 1 GB, and to 768 MB for the renderer. Our readers stop themselves at 384 MB before that.
3. **One preview at a time, and the newest wins.** Each has a number, so a stop that arrives late never hits the next one.
4. **A new process for each file, and no cache.** A repeated preview takes as long as the first, which is fast enough.
5. **Pictures are drawn on a canvas.** With an ordinary picture element the browser kept memory for each picture. Now it doesn't, and the page still has no permission to load any picture.
6. **No PDF viewer.** The one of the browser would run parts of the document.

## Speed

Windows 11, WebView2 159, Core i7-12700K, invisible desktop. From the press to the painted result, middle / slowest.

| | Milliseconds |
|---|---:|
| Small picture (320 × 200) | 54 / 71 |
| 12 megapixels | 224 / 226 |
| 99 megapixels, nearly the limit | 1,128 / 1,140 |
| Short text | 54 / 71 |
| Long text (the first 64 KB) | 87 / 92 |
| Fragments of a damaged PDF | 91 / 103 |
| Another preview while the largest picture is read | 55 / 66 |
| Each next picture with "Show one for each file", of which 150 are deliberate waiting | 270 / 284 |
| Worker gone after the program is closed or killed while it reads | 37 to 66 |

Memory: our own process stays at 60 to 65 MB. WebView2 grows during the first 160 pictures and then stays level up to 480: about 730 MB reserved, 240 MB in real use. Closing the review doesn't give that back; ending the program does.

## PDF pages on Windows

| Way | For | Against |
|---|---|---|
| `pdftoppm` of Poppler (built in now) | well known, runs scripts never, limits work | has to be installed; mends damaged files silently, so we mark them |
| **Windows' own renderer** (`Windows.Data.Pdf`) | on every Windows 10 and 11. A trial drew pages in 16 to 20 ms after the first (314 ms) and refused all damaged files | needs low-level code without the protection of Go, by my estimate 200 lines |
| PDFium | fast | a library of several MB to ship and keep up to date; not tried |

**Recommendation:** Windows' own renderer, in the same worker, as a small step of its own. It was only tried from a script, and with seven made-up files.

## Found and corrected on the way

- **A limit that hung.** A Go program that reaches the memory limit of Windows reports it and then stays. Our program now hears of the limit from Windows and ends the worker.
- **A limit in the wrong place.** The same limit, set on Linux, stopped every worker from starting. The new tests showed it; no published version has it.
- **A late stop** could end the wrong preview or worker.
- **Links were checked from the file upwards,** which already follows a link higher up. For previews the check now begins at the drive.
- **Memory of pictures** in the browser, see decision 5.

## What changes for the command line

Only on Windows, and only how helper programs run: no console window appears for them, they end together with our program, and our own readers can't use more than 1 GB. Names, reports and options are as before.

## Checks

| Check | Result |
|---|---|
| Build, `go vet` (Linux, Windows; build for macOS), formatting, staticcheck, all tests | passed |
| Race detector: engine, tools, preview, salvage, relate, collect, borrow, bridge | passed |
| Bridge, engine and tools tests run on Windows itself | passed; symbolic links skipped |
| The page in Chromium with the real bridge: smoke, explore, views, previews, axe rules for WCAG 2.2 AA | passed |
| Release build on an invisible Windows desktop: previews, closing and killing during one, all earlier views with 10,000 files | passed, reviews and sources unchanged |
| Speed of the other views with 10,000 files | as in M8b.2b |
| `npm audit`, `govulncheck`, `go mod verify` | nothing found |
| Profile of WebView2 searched for words and names of the previewed files | none found, no guarantee |
| Own connections of our process | none. WebView2 connects to Microsoft as before |

Not checked: symbolic links on Windows (the account may not make them; junctions were used), real OneDrive files (the mark was set by hand), `pdftoppm` itself on Windows (a stand-in was used), touch, other versions of Windows.

## Repeat it

As in [M8b.2b](m8b2b.md#repeat-it), and from `desktop`:

```bash
npm run build && npm run explore                                   # with previews.mjs
GOOS=windows go build -o worker.exe ./native/worker                # decision 1
```

```powershell
mkdir $env:TEMP\p
.\fixture.exe -sources $env:TEMP\p\real-files -out $env:TEMP\p\real # 74 made-up files and their review
.\worker.exe .\FileReview.exe $env:TEMP\p\real-files\picture.txt
.\quiet.exe powershell -ExecutionPolicy Bypass -File native\check.ps1 -Exe $PWD\FileReview.exe -Fixture $PWD\fixture.exe -Reviews $env:TEMP\p -Previews        # and with -Kill
.\quiet.exe powershell -ExecutionPolicy Bypass -File native\measure.ps1 $PWD\FileReview-measure.exe previews $env:TEMP\p\out.json $env:TEMP\p\real   # and with long at the end
```

## Checklist for the owner

For M8b.2b and M8b.2c together, with `desktop/FileReview.exe`. Make two reviews with `fixture.exe`: one with real small files as above, for the previews, and one with many, for the rest: `.\fixture.exe -files 10000 -family 100 -out $env:TEMP\p\many`. Or use one of your own files if you accept what the [privacy architecture](privacy-architecture.md) says.

- [ ] **Screen reader:** is the overview clear when it is read aloud? Is each new view announced once? Is "Picture shown, incomplete" heard after the press?
- [ ] **Keyboard only:** overview → number → file → Show text → scroll the text → relation → back. Is the focus always visible?
- [ ] **Ctrl and + to 200 %, and high contrast:** is anything cut off or invisible, also in a preview?
- [ ] **Overview:** does any number promise more than it says?
- [ ] **Versions and collections:** is it clear when there is no order, and that groups are suggestions?
- [ ] **Previews:** is it clear at once when something is missing (`cut.png`, `survey-cut.pdf`)? Is the difference between stored, extracted and recognised text clear?
- [ ] **"Show one for each file I open":** is it right that it starts switched off?
- [ ] **PDF:** do you need pages, or is the text enough?

## What should come next

1. **The checklist.** It decides whether M8b.2 can be accepted.
2. **M8b.2d, small:** PDF pages with Windows' own renderer, if you need them.
3. **Before any use with files from strangers, or a release:** put the workers in an AppContainer without network. That part of M8e could be done early, as previews make it more urgent. The job objects and the single entry for workers are ready for it.
4. **M8b.3** (decisions that are kept) only after 1. Nothing of it was begun.
