# M8b.3v | Desktop UX and integration audit

**The owner can start a meaningful 15-minute test today with Demo.** I reviewed
the M8b.3 desktop analysis branch at `3ad0eb5`, read [the implementation
report](m8b3.md) and repeated the workflow with synthetic material. The gate
for using private documents stays closed.

| Decision | Verdict | Basis |
|---|---|---|
| Owner, supplied synthetic files | **GO** | The staged Windows folder completed its own 354-file demo. Stop, forced exit, reopen and review were exercised. |
| Owner, trusted personal files | **NO-GO** | The readers inherit the owner's permissions. The checks on paths do not establish that a report is trustworthy. Private evidence persists. |
| Desktop workflow | **CONDITIONAL GO** | Local, ordinary analysis through review works. Optional recognition and model workflows, recovery from a failed replacement, and external storage need more work. |
| Accessibility acceptance | **NO-GO** | Automated checks and visual review cover part of the experience. Physical keyboard, assistive technology and real Windows display settings need human acceptance. |
| Distribution | **NO-GO** | Unrestricted analysis, unsigned private build, incomplete network evidence and no external security sign-off. |

## Owner test

On the tested Windows account, paste `%USERPROFILE%\FileReview-M8b3v\FileReview.exe`
into Explorer. The adjacent `FileReview-M8b3v.zip` is a private portable copy.
Extract the entire archive before launching. Keep **ReviewReader.exe** and
**ReviewPdf.exe** beside **FileReview.exe**. The Windows x64 host supplied
WebView2. I rebuilt the app and reader, used the existing native PDF helper
and verified page rendering. No development environment is required.

The checked ZIP holds 373 files. Its SHA-256 is
`9089916fe003c40a556addc7db014a828f7a8990f0f126a2d0fd2d4f48e7d920`.
I checked its CRCs and compared the three executable files and guide byte
for byte with the staged folder.

[First-use guide and printable checklist](m8b3v/START-HERE.txt) · [Screenshots](#screenshots)

Choose **Demo** only. Use Fast, Compare pictures, the usual results folder
and the default optional switches. Scroll to **Check before starting**, then
**Start analysis**. Follow a result count into the list. The 354-file
Windows run finished with warnings. It proposed 206 names, flagged 123 for
close review, found 44 duplicate groups, 20 version families, 92 collections
and 25 damaged files, and failed on three. The unreadable examples are
intentional. Check the evidence before accepting any suggestion. Close and
reopen from Recent analyses. The project calls a results directory a
“review folder”. Select the directory containing names.json to open one
manually. No command line, plan or file operation is needed.

### The five owner observations that matter most

1. **0–3 minutes.** Without the guide, can you choose Demo and tell where the app will save private results?
2. **3–5 minutes.** Can you tell which readers will run and what access you grant? Which settings require an explanation?
3. **5–8 minutes.** Stop, exit and go on. What work do you expect to be saved? Is the difference between a partial and a finished result clear?
4. **8–12 minutes.** Find a weak name, inspect its evidence, compare duplicates and open a collection. Can you explain why one proposal might be wrong?
5. **12–15 minutes.** Reopen a result with the keyboard. Try Narrator, a narrow window and enlarged text. Where does focus or context disappear?

Record the Windows build, setting, screen, action, expected result, actual
result and message. Include only a cropped synthetic screenshot. Reports
and journals can expose documents.

## What ran

**Windows.** The desktop harness created a hidden Windows desktop, used a
separate local application profile and WebView2 store, and drove real
folder dialogs and UI Automation. The owner desktop was not switched.
The two native workflow passes logged 37 successes on 994 files. I observed
eight active workers, a 2.4 s stop, persisted cancellation, force termination
with eight workers, worker exit within 0.7 s, discovery as interrupted in a
new process and successful resumption. A second window refused the active
job. Completion opened results, the duplicate count led to 124 groups, and
the recent entry reopened. Stop/save/close took 2.8 s. Repeated source
snapshots matched. A second native review used 74 synthetic files, including
text, image, damaged PDF and Office fragments, rejection of an enormous
image and a rendered PDF page. Ending the program during image decoding
also ended its reader. The executable was launched from the package outside
the checkout with the three programs and Demo. The test launchers and
fixture builder live outside the package.

**Production page and bridge.** Headless Chromium drove the bundled page,
real Go fixture bridge and engine with synthetic dialog paths. It covered
cancellation, invalid and overlapping directories, preflight, progress,
close confirmation, partial review, process death, restart, changed state,
history, repeated navigation, slow answers, search, evidence, versions,
collections, damaged material, duplicates, ordinary and restricted previews.
The automation compared path, size, modification time and content digests.
It also checked focus, automated accessibility rules, zoom and narrow layouts.
These checks complement the Windows run. The Chromium screenshots do not
capture native dialogs or Windows display scaling.

**Engine and CLI.** Desktop Begin calls the shared engine scan. The stages
are file analysis, relations, combining proposals and collections. The
journal and JSON reports are on the shared path. I sent a real 354-file run
through the production desktop service with damage recovery on, then ran
the CLI analyze command with the fast profile, identical-copy reuse and
damage recovery on that same source. All 354 paths and proposal objects
matched. The CLI tried unavailable optional parts by default. Desktop
disabled them, so stage reasons differed. CLI analyze covers the first
stage. The bridge wrote the remaining relation, combined and collection
reports. I verified source hashes and modification times across the desktop service run.
The two corpora generated separately on Windows and Linux gave different
counts. Use the included Windows folder as the reference.

| Capability | Observed contribution |
|---|---|
| Local names and extraction | Windows Demo reported 206 proposed names. The bridge recovered the title from survey.pdf and used it for a proposal. Real PDF reading, stored text and metadata ran. |
| Picture comparison | 70 images, 46 computed comparisons and five perceptual matches in the bridge run. This does not infer picture subjects. |
| Duplicates, versions and relationships | 44 exact groups with 123 members, 20 version families and 92 collections in the packaged run. Partial text overlap and image similarities were recorded separately from exact identity. |
| Damaged material | With recovery selected, 22 searches ran and one was abandoned. The truncated survey PDF contributed its title to a review-only suggestion. Preview showed the incomplete state. |
| OCR | Windows preflight reported absent Tesseract and PDF page converter. Linux found the converter alone. Native PDF viewing worked independently. No successful OCR inference. |
| Semantic image labels, vision-language descriptions, language models | Windows bridge with Balanced and both options on reported missing vision worker and VLM runtime. Neither configured directory contained the required installation. The desktop exposes picture description, no separate general language chat. No real label or generation inference. |

I used the installed readers only. No downloads, simulated model outputs or
setup commands were used to claim capability results. Missing options
explain the missing program or model. The path to a worker is poor first-use
guidance and can include the account name. The first run makes sense without
knowing the CLI. Advanced options still assume knowledge of memory limits,
worker counts, Tesseract languages and CPU/GPU choices.

## What the failures showed

| Probe | Observed result |
|---|---|
| Missing, empty or nested selection, invalid review, absent workspace | A missing folder blocks preflight until removed. Results inside the input are refused. Empty or damaged reviews give a selection error. The missing recent workspace offers removal. |
| Unknown data and denied read | In a three-file Linux directory, an unknown binary and readable text opened. A mode-000 file produced one failed read and a warning on the job. Unknown contents can have no proposal. |
| Source removed while running, files changed before resumption | Engine tests rename a synthetic directory during work and preserve the prior report on failure. A changed file gets fresh evidence. Files under test changed only where the test itself changed them. |
| Missing output before and during writing | Replacing the chosen output with a file blocked start. Renaming the active workspace and blocking its path after 250 ms produced failed status, a storage warning, no completed result and identical source hashes. A missing drive cannot save the last status. |
| No write access, low free space | A mode-0500 results parent was rejected on Linux. An ephemeral Go overlay substituting zero free disk space in the bridge produced “There is too little free space for the results.” Only the capacity reading was changed. This is a preflight simulation. |
| Interrupted publication | A directory in place of the relations report forced a rename failure after names were published. Recent analyses had treated the presence of names alone as finished. Fixed the status check and direct review opening to require the scan's final collections marker. The new regression test passes on Linux and Windows. |
| Interrupted journal, missing settings or reader | Engine tests covered a damaged journal, lost parts, changed files and invalid configuration. A damaged journal stops continuation with guidance to start again. Stale locks after a killed job are distinguished from an active second window. |

Failure during sequential report replacement still lacks an atomic rollback.
Keep the earlier analysis when retrying in a **new** folder. If storage fails,
look at the job state and the error before opening results. A physical disk
filling mid-write, a cable pull, a cloud provider and lost power were not
tested. I used controlled local changes only.

## What going on saves

Single Linux timing series with the engine timing harness, 354 synthetic
files, ordinary desktop settings, no active OCR or generative model.
The four steps of the cold run took 939, 10,590, 42 and 24 ms respectively.

| Run | Until stopped | Stop latency included | Next run to completion | Entries kept |
|---|---:|---:|---:|---:|
| Fresh | — | — | 11.64 s | 0 |
| Stop during opening | 0.45 s | 0.29 s | 11.39 s | 0 |
| Stop during text comparison | 2.85 s | 0.04 s | 11.87 s | 105 |

The 105 entries are a journal inventory, not 105 files skipped. The second
comparison still cost 11.05 s. Careful mode enumerates again, reads and
checks identity, and verifies changes. Exact copies can share work within a
run. The journal can keep successful OCR and labels by stage, worker
identity and content hash, text signatures and model answers by request
and settings. Changed bytes, settings or model identity can invalidate
a match. A new setup creates a new workspace. Engine tests covered rereading
a changed file and handling lost capabilities. Real OCR and inference speedups
remain unmeasured. The UI now describes matching saved results as a possible
saving instead of promising every finished operation will be skipped.

**Schedule a separate resumption milestone.** Measure cache hits and actual
time per stage on machines with those models. First target rebuilding
relations, which dominated this run. Reuse only with verified input hashes,
matching extractor, comparison settings and versions, and complete,
durable checkpoints. Recompute groups affected by changed, added or missing
files. Validate equivalent evidence against clean runs and test interruption
during publication. Preserve careful rereading and cap retention of private
intermediate representations. No cache redesign was made here.

## Trust boundaries

The prior fix identified explicit remote drives, but a recent path could
traverse a junction before validation. Recorded roots were probed with
filesystem calls, mapped drive letters qualified for preview and a changed
job could replace the locations shown before **Go on**. I moved link checks
ahead of destination inspection, checked Windows drive type, rejected unsafe
record and journal paths, and applied the guard to recent discovery, direct
history actions, reuse of folders, going on and previews. Resume now requires
the recorded roots to match the ones displayed. A blocked record gives a
reason and asks for a new direct folder choice. Forget still removes just the
entry. Recorded remote roots require a new manual selection.
Direct selection of a network source remains a deliberate network operation.

The Windows tests rejected UNC, device, relative and alternate-stream syntax
and synthetic junctions, including a parent and the unfinished directory.
Linux tests also covered symlinks and an altered record. The probes used
syntax and local redirections. No remote share was contacted deliberately.
No live mapped network drive, unusual reparse provider, automount, path
replacement race or packet capture was exercised. Drive classification and
path checks cannot exclude a race or every network-backed mount. A report
can still claim arbitrary **local** paths. Review the displayed roots and open
only workspaces you created. Preview is requested explicitly and ordinarily
checks the current file against recorded evidence, which itself can be forged.
Use trusted fixtures only.

Analysis processes run with the user's permissions. Restricted previews
require an explicit trust decision for ordinary analysis. An unavailable
restricted reader is refused in the tested preview paths. The ordinary mode
does not provide containment. Windows snapshots found no TCP connection
owned by the app at the sampled times. This misses transient connections and
other processes. WebView2 can communicate separately. There is no verified
offline guarantee. Recent entries store paths and timestamps, job records
hold roots, settings and errors, and the reports and journal can retain
names, text and derived evidence. Removing a recent entry does not erase any
of them. The tested UI errors omit source contents. I did not establish a
complete absence of sensitive details in native logs, crash dumps or browser
storage.

## Visual review and screenshots

I viewed the rendered screens, including a full-size setup and contact sheets.
The home screen puts the primary action first, and the stop dialog and
unfinished state are distinct. At 1280 × 800 the defaults, results location
and next action do not fit together on screen. I added first-run guidance
above the optional capabilities and corrected the claim that Fast reads each
file only once. Primary actions still require scrolling. The setup and running
screens leave substantial empty width. The completion counts are usable links
but the meaning of warnings needs a second visit to Overview. File and
version tables are dense, long paths truncate, and the right panel competes
with the list. The short label “Go on” requires context. No human keyboard or
screen reader verdict follows from the automated checks.

The page captures use the real bridge with a separate 226-file workflow and
synthetic review and preview fixtures. Expect different counts from Demo.
The Windows workflow was observed through UI Automation. These pictures
show the production page in headless Chromium.

| Choose and check | Analyse and reopen | Inspect the evidence |
|---|---|---|
| [First start](m8b3v/01.png) | [Progress](m8b3v/05.png) | [Summary](m8b3v/09.png) |
| [Source selected](m8b3v/02.png) | [Stopped](m8b3v/06.png) | [File](m8b3v/10.png) |
| [Settings](m8b3v/03.png) | [Forced interruption](m8b3v/07.png) | [Duplicates](m8b3v/11.png) |
| [Preflight](m8b3v/04.png) | [Resume](m8b3v/08.png) | [Collection](m8b3v/12.png) |
| [Picture](m8b3v/13.png) | [PDF page](m8b3v/14.png) | [Fragments](m8b3v/15.png) |

## Verification notes

The root Go suite, desktop bridge, fixture and reader packages, TypeScript
build, 15 UI tests, headless smoke and exploration checks passed with installed
Chromium. The final workflow ran again with the two extra captures. The Linux
desktop shell lacks GTK4 and WebKitGTK development metadata, so the full
desktop module could not build for native Linux. Windows production compilation,
private desktop automation and Windows path tests exercised the target.
The private archive contains the guide, screenshots, three executable files
and 354 made-up sources. There is no installer. No file operation or decision
feature was added.
