# M8b: proposal for the desktop workspace

Written for: the owner of the project, who decides what is built, and those who build it.

**Recommendation: Wails v3 with TypeScript and React, as a program of its own beside the command line.** The engine from [M8a](m8a.md) is ready for the read-only screens, review and export. Seven things are still missing; they are [listed below](#what-is-missing).

## Which framework

Checked on 31 December 2026 in the release lists, package registries, advisories and source code. The documentation site of Wails v3 refused automated access, so the points about v3 come from its release notes and source.

| | Wails v3 | Browser page served by the Go program | Tauri 2 |
|---|---|---|---|
| Version, licence | 3.2.0 of 23 Dec 2026, MIT. Stable since 26 Oct 2026 | no dependency | 2.13.1 of 12 Dec 2026, Apache-2.0 or MIT |
| Uses the engine | directly, in one process | directly, through an HTTP interface of our own | as a second program that Rust starts and talks to |
| Types for the page | made from the Go code | by hand, or with one more tool | by hand |
| Languages | Go, TypeScript | Go, TypeScript | Go, TypeScript and Rust |
| Choosing a folder | native dialog | **none**: a browser hides the path | native dialog |
| Progress and cancelling | events; calls can be cancelled | server-sent events | events, relayed by Rust |
| Previews | handler in the program, no open port | same handler, on a local port | relayed, or read from disk |
| Who else can call it | only the window | every program and web page on the computer that finds the port: needs a secret, and checks of `Host` and `Origin` | only the window, with a permission list |
| Windows | WebView2, no C compiler | any browser | WebView2, C++ build tools and Rust |
| Linux | GTK 4 and WebKitGTK 6.0 | any browser | WebKitGTK 4.1 |
| macOS | system WebView | any browser | system WebView |
| Size | 19.4 MB for Windows, against 17.3 MB for the command line alone | about the same as the command line | not measured; the engine comes as a second file |
| Accessibility | that of the web view. **Not tested here** | that of the browser, the best known | that of the web view |

**Why Wails.** The engine is written in Go, and a window that calls it directly needs neither a protocol nor an open port. Tauri has the better permission system, but would add a third language and a second process only to pass messages on. A local web page is the smallest step, but it can't choose a folder, and it opens the private reports to whatever else runs on the computer.

**Why v3 and not v2.** Version 2 (2.17.8) still gets fixes, but moving later would be "a real port", as its authors say. Version 3 has typed events and gets the new features.

**What speaks against it, and what to do:**

- **v3 is two months old.** Pin the exact version, and keep all calls to Wails in one Go file and one TypeScript file. Then v2 remains a way out.
- **Ten security advisories were published in October and November 2026,** half of them rated high. Many were about foreign pages or frames reaching the program. One more, GHSA-2p5f-2gx8-mh8m about frames on Linux, was only partly fixed in 3.0.0 according to its release notes. The workspace must therefore never show a foreign page or a frame, and never use the server mode.
- **Linux needs recent system libraries.** Which distributions have WebKitGTK 6.0 wasn't tested. The command line stays the way for older ones.

### What the prototype showed

A throwaway program with five calls was built and not kept:

- A separate module `github.com/djblackett/bootdev-hackathon/desktop` can use `internal/engine`. The main module gets no new dependency.
- TypeScript is generated for the real types, including pages such as `Page<FileRow>`, and every call can be cancelled.
- It builds for Windows without a C compiler. For Linux and macOS it was built with the `purego` tag; the normal way needs a C compiler there.
- **It was not started.** Nothing is known yet about its speed, its look or its behaviour with a screen reader. Step 1 below answers that first.

## What a person does

| Step | Screen | Engine | State |
|---|---|---|---|
| 1. Choose a folder | Start | `Engine.Scan` checks folder and workspace | ready |
| 2. Choose how much work | Start | `Config`, `Engine.Parts`, `Device`, `Check` | ready |
| 3. Analyse | Progress | `Job.Watch`, `Cancel`, `Status` | ready |
| 4. Look at names | Files | `Catalog.Files`, `Facets`, `File` | ready |
| 5. Look at related files | Groups | `Duplicates`, `Copies`, `Families`, `File` | ready |
| 6. Decide about collections | Groups | `Collections`, `Members`, `Review.Decide` | ready |
| 7. Settle what is unclear | Open questions | filters for doubtful groups and names to check | **choosing another name is missing** |
| 8. Prepare the plan | Plan | `PreparePlan`, `CheckPlan` | **editing is missing** |
| 9. Export rescued parts | Damaged files | `PreviewRecovery`, `Approve`, `Export` | ready |

A plan can be prepared and checked, and not carried out. That is M8d.

## Screens

Screens follow the tasks and not the flags. Advanced settings are folded away and show their defaults.

| Screen | Shows | From the engine | Later |
|---|---|---|---|
| **Overview** | last scan, what waits for a decision, damaged files, missing parts | `Workspace.Record`, `Review.Progress`, `Facets`, `Parts` | list of recent folders |
| **Files** | table with old and proposed name, type, confidence, review, damage | `Files` with filters, order, search and pages; 100,000 files in under 25 ms | |
| **One file** | picture or text, names with their evidence, relations, collections | `File`, `Picture`, `Text` | page pictures of PDF files |
| **Equal files** | groups with the space that extra copies take | `Duplicates`, `Copies` | |
| **Compare pictures** | two pictures side by side, with what the relation measured | `Picture` twice, `File` | marking the places that differ |
| **Versions** | a family in its stated order, or without one | `Families`, `Family` | showing changed passages |
| **Collections** | groups, members, reasons, doubts, decisions | `Collections`, `Members`, `Decide`, `Merge`, `Reset` | |
| **Damaged files** | what survives, whether it agrees with a checksum | `Surviving`, `Artifacts` | |
| **Rescued parts** | each part, chosen one by one, then a new folder | `Approve`, `Export`, `Unwritten` | preview of a part before the export |
| **Plan** | folders and names, open choices, problems | `PreparePlan`, `CheckPlan` | editing |
| **Settings** | preferences, installed parts, what is never done | `Defaults`, `Parts`, `Limits` | storing them |

- **Words matter more than colour.** "Proven", "likely" and "possible" are always written out, and a proposed name is never shown like a real one.
- **Tables load a page at a time** (`Window`, 200 rows at a time; the engine allows 10,000) and draw only the visible rows.
- **Every action works with the keyboard,** and progress is announced to screen readers.

## What is missing

These have to exist before the screens that need them. None needs a new model or a new analysis.

| # | Missing | Needed for | Risk without it |
|---|---|---|---|
| 1 | A person's own name for one file, or another proposed one, kept in `decisions.json` | step 7 | names could only be changed in the plan |
| 2 | Editing a plan through the engine, with `CheckPlan` after each change | step 8 | the page would write files itself |
| 3 | Pictures of PDF pages, made by `pdftoppm` in a bounded process and passed through the picture worker | one file | scans can't be judged |
| 4 | Preview of a rescued part before the export, without writing it | rescued parts | people export blindly |
| 5 | Stored preferences in a private file with a form of its own | settings | they are lost at every start |
| 6 | A notice when sources change while a review is open | all | a person decides about a file that is gone. Plans and exports check again, so nothing wrong is written |
| 7 | A tested start on macOS, and builds that are signed | release | macOS has never been run, only compiled |

**A step that applies a plan is not in this list.** It is M8d and needs its own design: verified copies, a receipt, undo.

## Threat model

The person trusts the program and not the files. Files may come from a stranger or a broken disk, and may be made to attack the reader.

| Threat | What protects today | What M8b must add |
|---|---|---|
| **A file attacks its parser** | readers run in worker processes with limits for memory, time and work; a crash costs one file | nothing. **Workers aren't a sandbox:** they run with the rights of the person. See below |
| **Text from a file becomes part of the page** | the engine returns plain text without control and direction characters | insert it only as text, never as HTML; a content security policy without inline scripts, frames or foreign addresses |
| **Active content** (macros, PDF and HTML scripts) | never run, never handed out | no viewer that opens the original. "Open with another program" needs a click and a warning |
| **A picture attacks the web view** | the worker decodes it and draws a new JPEG | show only those, never the stored bytes |
| **The page asks for any file** | calls take the id of a listed file and check that it is unchanged | bind no function that takes a path, except the folder dialog in Go |
| **Writing to a wrong place** | export needs a new folder outside the sources, follows no links and replaces nothing | show the full path before the approval |
| **Someone else calls the program** | it opens no port | no server mode, no debug tools in a release |
| **The model server is reached by others** | private socket on Linux; on Windows a local port with a secret made for each start | nothing |
| **Private reports leak** | readable by the owner only; journals and signatures never enter a report | keep nothing in the storage of the web view; no paths in logs or crash reports; "delete this review" in the overview |
| **A deceptive name** (`invoice.pdf.exe`, reversed letters) | names are built from allowed characters | show the true extension apart from the name |
| **A bad update or package** | – | pinned versions, checksums for releases, `govulncheck` before each |

**The largest open risk** is that a worker keeps the rights of the person: a fault in a decoder that runs code could read other files. Go code makes that unlikely, but Tesseract, Poppler and the model programs are written in C and C++. M8e should look at a real sandbox for each system.

## Steps

| Step | Result | Done when |
|---|---|---|
| **M8b.1** Window | opens an existing review folder and shows the file table | 100,000 files scroll smoothly on Windows and Linux; the table works with keyboard and screen reader. **If not, stop and look at the browser variant** |
| **M8b.2** Looking (done: [equal and related files](m8b2a.md), [versions, collections, overview](m8b2b.md), [previews](m8b2c.md)) | one file, equal files, versions, pictures, collections, all read-only | hostile sample files show nothing active and load nothing |
| **M8b.3** Scanning | choose, check, start, watch, cancel, go on | killing the window at any moment loses no finished work |
| **M8b.4** Deciding | review, own names (missing 1), preferences (5) | the command line and the window can be used in turn on one folder |
| **M8c** Rescuing and planning | parts with preview (4) and export, plan with editing (2), PDF pages (3) | no source changes in any test; every file written was approved |
| **M8d** Applying a plan | separate design and approval | – |
| **M8e** Safety and release | sandbox, signed builds, macOS, full review of this table | – |

The first step is small on purpose: it tests the three things that M8a couldn't.

## Sources

[Wails releases](https://github.com/wailsapp/wails/releases), [release notes of v3.0.0](https://github.com/wailsapp/wails/releases/tag/v3.0.0), [advisories of Wails](https://github.com/wailsapp/wails/security/advisories), [Tauri releases](https://github.com/tauri-apps/tauri/releases), [Tauri: what is needed](https://v2.tauri.app/start/prerequisites/), [Tauri: other programs](https://v2.tauri.app/develop/sidecar/), [Tauri: permissions](https://v2.tauri.app/security/capabilities/), [GitHub on local servers and DNS rebinding](https://github.blog/security/localhost-dangers-cors-and-dns-rebinding/).
