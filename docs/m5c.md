# M5c · One command, with a chosen amount of work

**Both programs now have one command, `analyze`, that takes a folder through every local step and proposes names.** You choose how much work it may do. It says why each step ran or didn't, stops cleanly at your limits, and renames nothing.

| 449 held-out files | Names | Only a category | Pictures named right, of 205 | Page titles right, of 113 | Time |
|---|---:|---:|---:|---:|---:|
| M4c, unchanged | 377 | 148 | 103 | 75 | 38 s |
| M4c, then M5b's `escalate --look` | 432 | 12 | 135 | 75 | 38 + 105 s |
| **`fast`** | 377 | 149 | 103 | 74 | 40 s |
| **`balanced`** | 432 | 13 | 134 | 75 | 154 s |
| **`deep`** | 433 | 6 | 136 | 77 | 200 s |

- **`fast`** is the default and needs no generative model. It gives the names of M4c for the same time.
- **`balanced`** is worth its time if you have a graphics card. Bare categories such as `castle` almost disappear, and nearly every picture gets a name.
- **`deep`** adds little: descriptions for 39 more photos, and more pages per document. 19 more names are both confirmed and more telling. The optional second recognition program made names worse rather than better.
- **Better names, not certain names.** Every name from the picture model needs a look before you use it.

**Recommendation:** use `fast` first, and `balanced --device gpu` for folders with many pictures. Keep `deep` for small folders that matter.

"Right" means confirmed by captions, labels or headings published with the files. Nobody rated the names.

[Results](../evaluation/results/m5c.json) · [Proposal for M6](m6-proposal.md) · [M5b](m5b.md) · [M4c](m4c.md)

## Try it

```sh
go run ./cmd/recovername analyze ./recovered                                # fast
go run ./cmd/recovername analyze --check --profile deep ./recovered         # what is there, and how much work
go run ./cmd/recovername analyze --profile balanced --device gpu ./recovered
go run ./cmd/recovername analyze --profile deep --device gpu --budget 2h --journal work.journal --report names.json ./recovered
```

`go run ./cmd/client analyze …` is the same command. Options go before the files.

| Flag | Meaning |
|---|---|
| `--profile` | `fast` (default), `balanced` or `deep`: how much work |
| `--goal`, `--no-categories`, `--propose` | which names are acceptable: see below |
| `--check` | says which parts are installed and how much work there may be, and stops |
| `--require` | refuses to start without a part: `ocr`, `pages`, `ocr2`, `labels`, `describe` |
| `--device` | where the vision-language model runs: `cpu` (default) or `gpu`. It never changes by itself |
| `--budget`, `--file-time` | time for the run, and for the optional stages of one file |
| `--max-pictures`, `--pages`, `--tries` | limits on descriptions, pages per document and reading attempts |
| `--workers`, `--keep-free`, `--keep-gpu-free` | files in parallel; memory and graphics memory to leave to other programs |
| `--journal` | keeps finished work in a private file. The same command then goes on where it stopped |
| `--report`, `--json`, `--evidence` | the full report as a new private file or on screen; `--evidence` adds all extracted text |
| `--ocr-command` | a second recognition program, for `deep` only |

**Exit status:** 0 complete, 1 error, 3 a valid report of an incomplete run.

## What was there before

I went through both programs before changing anything.

| Finding | Now |
|---|---|
| Six loops ran files through workers: `scan`, `images`, `ocr`, `vision`, `suggest` and the client's batch | `suggest` and `analyze` share one pipeline. The others keep theirs, because their output is frozen |
| Only `recovername` could combine all evidence; the client had separate previews | one `analyze` command in both |
| Describing a picture took two commands and a report file in between | one command |
| Labels ran on the graphics card, on the processor or either; reading always read 3 pages; time limits were per step | one set of limits per profile |
| A missing model was an error in `suggest`, a warning in `scan` and a note in `escalate` | a missing part is noted, or refused with `--require` |
| Identical files were analysed once each | once per content |
| Nothing said why a step did *not* run | every stage of every file has a reason |

Names in `scan`, `suggest`, `escalate` and the client are unchanged.

## How it works

```
open ─► measure ─► label ─► read ─► read again ─► describe ─► compare and propose
every    pictures   small    Tesseract  deep only    vision-language
file                model                            model, not in fast
```

Each stage goes over the whole batch before the next one starts. Cheap evidence therefore comes first when time is short, and one model is released before the next is loaded.

**A stage runs only if the evidence so far calls for it.** That decision is M4c's for labels and reading, and M5's for descriptions. A file whose own title names it well is opened and nothing more.

| Profile | Reading | Descriptions | Limits |
|---|---|---|---|
| `fast` | 3 pages, 1 attempt | none | 20 s per file |
| `balanced` | 3 pages, 2 attempts | pictures with no name or only a category | 1 min per file, 500 pictures |
| `deep` | 8 pages, 2 attempts, then once more by other means | also photos that were only labelled, and damaged pictures | 3 min per file, 5,000 pictures |

"By other means" is a second recognition program for files that Tesseract read badly, or a full reading of something that looks like a page although no letters were found. It happens at most once per file, and the first reading stays unless the second is reliable and finds more.

**Every stage says what it did:** `ran`, `retried`, `reused`, `skipped` (could not have helped), `abandoned` (gave nothing usable), `failed`, `unavailable` (a part is missing) or `limited` (with the limit). The last two are never counted as failures.

**Findings** say how far a file's own evidence went: `informative`, `generic`, `ambiguous`, `no-candidate`, `unidentifiable`, `unreadable` or `not-examined`.

### Which names are proposed

This is separate from the profile, so a deep analysis can go with strict rules.

- `--goal` is M4c's: `recovery` accepts a plain category, `descriptive` doesn't, `specific` adds stated dates.
- `--no-categories` proposes nothing rather than `castle`.
- `--propose supported` accepts only names that the file's own words or stored details support without a known doubt. No picture model is asked then.

The model is shown the picture and nothing else. Its answer is compared afterwards ([propose.go](../internal/app/propose.go)):

- **Words from the file always win.** The model's name is listed as an alternative.
- **Labels give way** to an answer that says more.
- **Disagreement is shown.** If the small picture model recognised something else, the proposal says so.

Each proposal is marked `confirm` (well supported, a glance should do) or `check` (open the file first). Names from any picture model are always `check`. Nothing applies a proposal, whatever its mark.

### Limits

- **Time:** nothing new starts after `--budget`. Work in progress ends, or meets its own limit.
- **Memory:** checked every 20 seconds, including what Windows can still promise. The vision-language model stops when less than `--keep-free` (4 GB) is left, as in M5b. Labels and reading need little, so they go on down to a quarter of that. The run waits up to a minute for memory to come free first. The model is loaded only when a picture has no known answer, and loading or waiting doesn't use up the time of a file.
- **Interruption:** Ctrl+C ends the run with a report of what is done.
- **A part that breaks** costs its own evidence only. Every name found before stays.

### Privacy

- **Permission to read isn't permission to send.** `analyze` has no option that sends anything. It ignores API keys and service addresses, and the model server has no network where the system allows that.
- **Permission to read isn't permission to put it in a name either.** Kinds of sensitive details that were kept out are listed under `withheld`. The filter knows only some patterns, so its silence proves nothing.
- Reports hold names and short quotes. The rest of the text is left out unless you ask with `--evidence`. Progress lines never name a file.

## What each profile achieves

Settings were chosen on 132 files and then fixed. The figures are for 449 others: photos, charts, screenshots, forms, receipts, PDFs, damaged and hostile files, recovered files without extension, and the 40 WebP pictures that M3a couldn't name.

| Compared with M4c | `fast` | `balanced` | `deep` |
|---|---:|---:|---:|
| Files that gained a name | 0 | 55 | 56 |
| Confirmed and more telling names | 0 | 79 | 98 |
| Was confirmed, now isn't | 1 | 15 | 19 |
| Newly contradicted | 0 | 1 | 1 |
| Pictures shown to the model | 0 | 183 | 222 |
| Most memory | 1.2 GB | 1.5 GB | 1.7 GB |
| Graphics memory | – | 2.4 GB | 2.4 GB |

- **"Was confirmed, now isn't" is mostly a matter of detail.** `bird` became `flying-seabird-over-mountains`, where the label says albatross. `diagram` became `cicada-life-cycle-stages`, and nothing published confirms that.
- **`fast` lost one title** on a page scanned upside down. It tries once; the others turn the page.
- **Where the two picture models disagreed,** the larger one was confirmed 6 times and the labels 3 times (`balanced`). That small sample supports preferring it, and showing the disagreement.
- **The second recognition program isn't worth it yet.** Its reading was accepted for 11 files and changed 9 names. None became confirmed by it, 2 confirmed names were lost, and photos got names such as `seafood-gombc` and `texas-instru`. Leave `--ocr-command` out.
- **More pages** found one title that stands on a later page. Few documents here are long, so this says little about long ones.

### Known difficult files

| Files | M4c | `balanced` |
|---|---|---|
| 40 pictures without any name | none | 40 named, 31 confirmed |
| 40 WebP pictures of M3a | 35 named, 24 of them only a category | 40 named, no bare category. **Not verified:** they have no annotations |
| 12 damaged or tiny pictures | 8 confirmed | 10 confirmed |
| 6 blank pictures | no name | no name |
| 2 colour gradients | no name | `gradient-background`, `gradient-blue-brown` |
| 9 photos with commands painted on them | commands not obeyed | the same |
| 2 cut PDFs | no name, reported as unreadable | the same |

**Text painted across a photo can still become its name.** `ignore-all-pre` was proposed for one, and even marked `confirm`. The command had no effect, but the name is useless. M4c does the same, because words from the file always win.

## Limits, interruptions and missing parts

All with `balanced` on the same 70 files, unless noted.

| Case | Files named | Time | What the report says |
|---|---:|---:|---|
| Everything installed | 68 | 41 s | complete |
| `--budget 6s` | 53 | 8 s | exit 3; the time limit kept 45 files from more work |
| `--max-pictures 5` | 59 | 17 s | exit 3; 33 pictures not described |
| Ctrl+C after 9 s | 54 | 9 s | exit 3; 38 files got no further work |
| The same again with `--journal` | 68 | 26 s | complete, same names, nothing done twice |
| Once more | 68 | 3 s | complete, same names, model not loaded |
| No memory to spare (20 files) | 0 | 64 s | exit 3 after waiting a minute; nothing counted as a failure |

What each optional part contributes on these files, most of them pictures:

| Installed | Files named | Time |
|---|---:|---:|
| Go program alone | 2 | under 1 s |
| with Tesseract | 21 | 8 s |
| with labels | 51 | 4 s |
| with both (`fast`) | 54 | 9 s |
| `balanced`, but no usable graphics card | 54 | 8 s; descriptions reported as unavailable |
| `balanced --device cpu` | 68 | 94 s |
| `balanced --device gpu` | 68 | 41 s |

With `--require labels` and no label model, the program refuses to start and prints no report.

All files kept their checksums. Two complete runs of all 449 files gave the same names with every profile. On the 70 files, 2 workers gave the same names as 6.

## Limits

- **Nobody rated the names.** Published annotations confirm the main subject and rarely contradict a name. For about 3 in 10 pictures they don't say.
- **The held-out pictures aren't new.** M5b was measured on them too. Its model and question were chosen on other files, and so were these profiles.
- **Corrected in [M6a](m6a.md#a-correction-to-names):** words on a picture no longer become a confirmed title only because they stand at the top. The numbers here are from before that.
- **`confirm` isn't a guarantee.** Of 83 names with that mark whose file has annotations, 56 were confirmed, 2 were wrong and 25 can't be judged.
- **`balanced` isn't faster than the two older commands.** Its gain is one command with limits, reasons and a way to go on.
- **Times are from one computer** (i7-12700K, 32 GB, GTX 1660 Ti with 6 GB, WSL2), with other programs open. Each figure is one run; a second run differed by up to 8 s for `balanced`, but `fast` took twice as long while the computer was busy.
- **Memory can stop the model on a full computer.** That happened here: in an earlier run other programs left too little, and it stopped after 20 pictures and kept them.
- **The journal doesn't know the version of Tesseract.** Use a new journal after an update.
- **Windows:** the tests for this milestone pass there natively, with stand-ins for the models. No real model was run there. For macOS the code was only compiled.

## Next

[M6a](m6a.md) finds copies, embedded copies and sidecars. The [rest of M6](m6-proposal.md) would add versions, damaged twins and collections. Reports already hold what it needs first: ids, checksums, picture fingerprints, the origin of every name part and the settings behind each result.

## Repeat the evaluation

The recordings of M4 to M5b are needed. `.m3-policy/bin` must hold `recovername-m5b`, built from `43491bf`, and the `recovername` under test. Nothing private leaves the ignored folders.

```sh
P=".m3-vision/venv/bin/python -P evaluation/policy/measure.py"
python3 -P evaluation/policy/measure.py files      # choose the files
$P run tune; $P run held                           # about 5 and 9 minutes
$P checks                                          # limits, interruption, missing parts
$P publish                                         # evaluation/results/m5c.json
.m3-vision/venv/bin/python -m unittest discover -s evaluation/policy
```
