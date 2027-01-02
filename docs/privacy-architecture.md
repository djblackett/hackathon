# Privacy architecture of the desktop program

Written for: the owner of the project, and people who work on it or judge whether it fits their files.

File review shows private names, paths, texts and, if asked to, what is in files. This page says what keeps them on the computer, how each point was checked, and what is only assumed. It describes the desktop program in `desktop/`. For the command line see [M0](m0.md).

**In short:** our own code makes no connection, and everything works without a network. Microsoft's WebView2, which draws the window, does make one, encrypted and with unknown contents. So the program must not be called "offline" or "isolated from the network". That connection is accepted for internal prototypes only, not for a public release.

## Who can do what

| Part | Sees | Network |
|---|---|---|
| Go program (engine and bridge) | the chosen review; during an analysis the chosen folders | makes no connection and opens no port. A folder on another computer is read over the network if a person chooses it |
| Page (HTML, script) | answers of the bridge: names, paths, evidence, at most 100 rows each | forbidden by its content policy, except for the program itself |
| WebView2 (Edge, by Microsoft) | everything that the page shows | **has the rights of the user, and uses them** |
| Workers of an analysis: our program, started again, and optional programs such as Tesseract if chosen | the files of the chosen folders | use none, but **are not kept from it**, in any mode: they have the rights of the user |
| Workers of a preview: our program, started again, and `pdftoppm` if installed | one source file, which a person asked to see | use none, but **are not kept from it**: they have the rights of the user |

## What was checked

| Statement | How | Status |
|---|---|---|
| All functions work without a network | Linux: bridge, engine and every view in a namespace with no interface up. Windows: the whole program, in a container without network rights, opened and browsed 10,000 files in all views | **established** |
| Our process makes no connection, and nothing listens | connection tables on Windows during every check | established for those runs |
| The page reaches nothing else | content policy, and a browser test that fails on any other request | established |
| A review is not changed | checksums, sizes and times after each stage, also with 2,950 damaged reviews | established for those runs |
| The page can't name a file to read | no method takes a path; ids are looked up in the open review | established by tests |
| Paths in a report are not followed while browsing | network paths, devices and streams in a report stay text | established by tests |
| A preview opens only the file that was analysed, on this computer | path judged before Windows is asked; links, cloud files and changed files refused; checksum compared up to 256 MB, above that only the size | established by tests, except for a drive letter that stands for a network drive, which is allowed |
| A preview changes no source file | checksums, sizes and times around all previews of 33 files | established for those runs |
| WebView2 gets no camera, microphone, location, notification or clipboard reading | refused when the window is made | set; not tried out |
| The WebView2 profile holds no report text | searched for paths and proposed names after browsing 150 views, and for words and names of previewed files after about 1,500 previews | none found, **no guarantee** |
| What WebView2 sends | encrypted | **unknown** |
| WebView2 behaves the same after its next update | – | **unknown**, it updates itself |

## What an analysis leaves on the disk

| What | Where | How long |
|---|---|---|
| Reports: names, paths, titles, evidence | a new folder in `%LOCALAPPDATA%\File review\Analyses`, or where the person chose | until somebody deletes it. The program never does |
| Journal: **texts**, signatures, answers of models | `journal` in the same folder | the same |
| Settings and folders of the last run | `job.json` in the same folder | the same |
| The last 30 analyses: folder and time | `recent.json` beside `Analyses` | until removed from the list |

All are readable by their owner only, and none is encrypted. The window says before the start that results are confidential and stay.

**Folders on other computers.** Asking for such a folder tells that computer who asks. So the list of earlier analyses never touches one by itself, and a record that somebody else wrote can't make the program do so: the window names the folder, and a person decides.

## Connections, by cause

Watched on Windows 11 with WebView2 159, twice at rest for 30 seconds and twice while the program browsed 150 views by itself. Both used a new profile.

| When | First start with a new profile | Second start |
|---|---|---|
| 2 s after the start | none seen | this computer, port 80 (`::1`), for the program's own address. Nothing answers there |
| 5 to 6 s after the start | none seen | HTTPS to Microsoft (`52.96.*`) |
| While browsing | none seen | nothing more |

- **Starting causes it, browsing doesn't,** as far as these short runs show. A longer check also saw `150.171.27.11`, another Microsoft address.
- It comes from WebView2's browser process, not from the page or from our program. Microsoft's sign-in library `oneauth.dll` is loaded there and may be the reason. That is not proven.
- **What can't be known from outside:** the contents, as they are encrypted. Addresses and times don't say that nothing of a review is in there. Nothing hints that it is, but the process draws the page and could read it.
- Connections shorter than 200 ms can have been missed.

## Settings of WebView2

Only documented options that Wails offers are used.

| Setting | Choice | Why |
|---|---|---|
| Permissions | all refused | the page needs none |
| Context menu | off | it offers to save and print. Ctrl+C still copies |
| Autofill, passwords, sign-in with the Windows account | off (default of Wails) | not needed |
| Shortcuts of the browser | off (default of Wails) | no printing, no developer tools. The page brings its own keys for larger text |
| Profile folder | `%LOCALAPPDATA%\File review\WebView2` | the default is in the part that companies copy to a server |
| SmartScreen | off (Wails does that itself) | it checks addresses with Microsoft, and the page has only one |
| Private mode, own crash reports | **not offered by Wails** | would need a change of Wails |
| Feature switches | none | Microsoft [advises against them](https://learn.microsoft.com/en-us/microsoft-edge/webview2/concepts/webview-features-flags), and those tried had no effect |

**What stays on the disk.** WebView2 keeps its profile after the end, 5 to 7 MB at first. It holds caches and settings. The page stores nothing, and its answers are marked as not to be kept. A profile of an earlier test version may still be in `%APPDATA%\FileReview.exe`; it can be deleted while the program is closed.

**A new profile for each start is not used as protection.** No connection was seen on first starts, but Microsoft doesn't promise that, and a longer look may find one.

## How the network could really be closed (design only)

Nothing of this is built for the window. For the readers of previews the second way exists since [M8e.2](m8e2.md), as a setting that is off at first.

| Way | Effect | Problem |
|---|---|---|
| **AppContainer without network rights, for the whole program** | Windows refuses every connection, also those of WebView2. **Shown to work** with our test tool: all 7 processes were inside | see below |
| The same only for the workers | documents from strangers are read without network and without access to other files. **Built for previews**, see [M8e.2](m8e2.md) | the window still connects, and the readers of a scan are not included |
| Firewall rule for `msedgewebview2.exe` | blocks it | needs an administrator, and hits every other program that uses WebView2 |
| Another way to draw the window | no Microsoft process | a migration, and not planned |

Open questions for the first way:

1. The container can't read the user's folders. The chosen folder would have to be granted to it, or read by a small helper outside that passes on only what the bridge passes on now.
2. Before opening a file, the program checks every folder above it for links. In the container even `C:\` can't be looked at, so the check refuses everything. The test gave the review a temporary drive letter; a finished program needs a real answer.
3. The folder dialog runs in our process and would show the container's view.

**Recommendation:** the workers come first, as they face files from strangers and need neither network nor windows. M8e.2 did that for previews. The readers of a scan are next, then the window. For a public release, either the window is contained or the user is told about the connection before the first review is opened.

## What the program doesn't protect against

- other programs of the same user, and administrators
- WebView2 or Windows themselves
- someone who can change the program or its reports. Changed reports are checked for form, not for truth
- screenshots, screen sharing and the clipboard

Worker processes and limits of time and memory are **not a sandbox**. An ordinary worker has all rights of the user. A file that takes over such a reader through a fault in it could read other files and use the network. See [M8b.2c](m8b2c.md#is-it-safe).

**Contained mode** (`FILE_REVIEW_CONTAINED=1`) changes that for previews only: their readers can open no file, make no connection and start no program, and no copy of a document is written. The PDF renderer can still read the registry of the user. The window says for each preview how it was made. This says nothing about the window itself, WebView2, or an analysis. Before an analysis in contained mode the window asks the person to confirm that they trust the files. See the [verdicts](m8e2.md#five-verdicts).

Small pictures and texts of previews are handed to WebView2, as everything else that is shown. They are not stored on purpose; what WebView2 or Windows write to the disk under pressure, such as the page file, is not known.

## Repeat it

On Windows, from `desktop`, with the programs of [M8b.2b](m8b2b.md#repeat-it). Use made-up reviews only. Nothing appears on the screen.

```powershell
.\offline.exe $env:TEMP\test\FileReview-measure.exe $env:TEMP\test full-10000       # without network; the folder holds both
.\quiet.exe powershell -ExecutionPolicy Bypass -File native\network.ps1 -Exe $PWD\FileReview.exe -Profile $env:TEMP\profile -Seconds 30
```

On Linux: `unshare -rn npm run explore`.
