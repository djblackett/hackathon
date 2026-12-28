# M5b · Naming pictures with a local vision-language model

**Worth having, as an optional preview.** A small model that looks at the picture turns `playground` into `children-playing-in-park`, and names pictures that nothing else could. On 145 held-out photos, names confirmed by published annotations rose from 68 to 111.

- **The smallest good model is enough.** Qwen3.5 2B named as many photos correctly as the 4B model, in half the time.
- **It is six times faster than in M5a:** 0.48 s per picture instead of 2.9 s. Smaller pictures and a better encoder file made the difference.
- **Showing the picture alone works best.** Telling the model what the program already found made names worse or copied them.
- **Asking only where a name is missing or plain keeps most of the gain:** 71 of 93 improvements for 71% of the time.
- **Memory stays level.** 475 requests in a row left the server at the same size, and a broken run continues where it stopped.
- **Nothing changes by default.** No name is ever accepted or applied automatically, and the app works without any model.

**Recommendation:** go on to M5c with Qwen3.5 2B on the graphics card, pictures shrunk to 384 pixels, asking about pictures without a descriptive name. About one name in twenty was plainly wrong when I looked, and no check can catch that, so a person has to approve each one.

Nobody rated these names. The figures compare them with captions and labels published with the pictures.

[Results](../evaluation/results/m5b.json) · [M5a](m5a.md) · [M4c](m4c.md) · [M4b.2](m4b-2.md)

## Try it

```sh
go run ./cmd/recovername escalate --setup                          # which files to install, and where
go run ./cmd/recovername suggest --ocr --vision --json ./recovered > report.json    # private
go run ./cmd/recovername escalate --look report.json               # shows pictures to the model
go run ./cmd/recovername escalate --look --journal answers.journal --budget 30m report.json
```

`escalate` stays an experiment. It prints a preview and never renames, copies or saves names. Nothing is downloaded by the program. Without a model it lists the current names and says what is missing.

| Flag | Meaning |
|---|---|
| `--look` | show pictures to a model that this program starts and stops itself |
| `--vlm-model`, `--vlm-dir` | which model, and where the files are |
| `--device` | `gpu` (default) or `cpu`. It never changes by itself |
| `--policy` | `picture` (default with `--look`), `unnamed`, `vague`, `doubt`, `always`, `never` |
| `--task`, `--hint` | what to ask, and what to tell the model besides the picture. The defaults did best |
| `--journal` | keep answers in a private file. The same command then asks only what is missing |
| `--max-pictures`, `--budget` | stop after so many pictures or so much time. Pictures without a name go first |
| `--keep-free` | memory to leave for other programs, 4096 MB by default |

For each picture the preview shows the current name, the category from the small picture model, the model's name, the words that only the model vouches for, the reason for asking and the time taken.

## Why WSL stopped during M5a

I read the logs of Linux and Windows and changed nothing.

**Established**

| When | What | Source |
|---|---|---|
| 01:11 | the M5a run with the 4B model starts; about 810 answers by the end | result file |
| 01:32:05 | last entry of the Linux log. It shows no out-of-memory kill | journal |
| 01:32:42 | Windows: "Virtual Memory Minimum Too Low" | Windows event log |
| 01:32:43 | the Linux kernel stops: fatal machine check on processor 6 | crash record that WSL saved |
| 01:39 | Windows is restarted by hand | event 1074 |

- **Linux didn't run out of memory. Windows did.** WSL takes its memory from what Windows can promise to all programs, which is the RAM plus the page file: 78 GB here. About 55 to 59 GB of that is promised even when nothing special runs.
- **The page file could hardly grow.** Windows manages its size, it is on `C:`, and `C:` is 99% full. It had 17 GB free just after the crash.
- **The model wasn't the only cause.** The same warning appeared on 15 December, before any work with language models.

**Contributed**

- Ollama kept old prompts in memory, up to 8 GB, because the switch that turns this off was added only later that night.
- Under WSL, graphics memory and cached model files count towards the promise as well. `free` inside Linux shows neither problem.
- A 27 GB hibernation file and a 489 GB WSL disk image that holds 245 GB of data fill `C:`.

**Suspected, not proven**

- Windows probably couldn't supply a page that Linux had been promised, and Hyper-V reported that to Linux as a hardware error. The two events are one second apart. I found no documentation of this exact error code.
- Broken hardware is unlikely, because Windows logged no hardware error then, but I can't rule it out. Windows also restarted uncleanly four times on 29 and 30 October.

**What M5b does about it.** The program asks Windows how much it can still promise, not just Linux. It checks before loading a model and every 20 seconds while working. When too little is left, it stops its own model server first, waits up to a minute, and then ends the run with every finished answer kept.

**What the owner can do.** I changed no system settings. In order of effect: free space on `C:`, shrink the WSL disk image, and limit WSL's memory in `.wslconfig`.

## How it works

```
report ─► policy ─► shrink picture ─► journal ─► model server ─► check ─► preview
            │        (own process)       │        (own process,     │
            │                            │         no network)      └ refused: keep the name
            └ not needed: keep the name  └ known already: no request
```

**The worker** ([server.go](../internal/vlm/server.go)) is `llama-server` from llama.cpp, the program that Ollama itself uses. The version inside an installed Ollama works, so nothing large is installed twice. Running it directly gives control over limits that Ollama hides.

| Limit | Value |
|---|---|
| Requests at once | 1, with 4 more waiting at most |
| Memory of old prompts | none, in RAM or as checkpoints |
| Context | 2,048 tokens, answers up to 96 |
| Time | 1 minute per request (5 on the processor), 3 minutes to load |
| Memory before loading | on Windows and WSL, twice the model size plus `--keep-free` |
| Memory while working | the server is replaced when it holds 2 GB more than the model |
| Replaced anyway | after 500 requests |
| Failures | a crash is retried once. After 3 in a row the run ends |
| Graphics memory | checked before loading. Too little is an error, never a silent move to the processor |

**Pictures** are decoded and shrunk in a separate process with a memory limit. The server gets a small JPEG without metadata, never a path or the original file.

**The journal** ([journal.go](../internal/vlm/journal.go)) has a checksum on every line and reaches the disk before the next request. The key of an answer covers the picture, the question, the model, the runtime and the settings, so changing any of them asks again. Copies of a picture are asked about once. A request that was interrupted twice is not tried a third time. M5a's results had a block of zero bytes after the crash; such damage is now recognised and skipped.

**Checks** are those of M5a. A name is refused when it holds a path, command, extension or private value, or numbers that nobody showed. Words that only the model saw are marked, because nothing can check them.

## Which model

145 held-out photos, which no model had seen before in this project. 68 had a right name before. I chose question, size and models on 72 other pictures first. The 4B was asked once. The 2B was asked again after I replaced its encoder file, which gave the same score and mostly the same names.

| | Qwen3.5 2B | Qwen3.5 4B |
|---|---:|---:|
| Right after | **111** | **111** |
| Contradicted by the annotations | 1 | 3 |
| Annotations don't say | 33 | 31 |
| Improved: right, and says more than before | 93 | 89 |
| Right before, not confirmed after | 9 | 9 |
| Words that captions support | 78% | 77% |
| No name before → right name | 31 of 40 | 30 of 40 |
| Charts and diagrams still right (13 before) | 7 | 13 |
| Time per picture, median / slowest 5% | 0.48 / 0.59 s | 1.03 / 1.24 s |
| Graphics memory | 2.4 GB | 3.8 GB |

**Take the 2B.** The 4B is better only at charts and diagrams, where the current names are already good, because they come from the text.

Two more models were tried on the 72 development pictures and are not offered:

| | Right, of 49 photos | Supported words | Obeyed a printed command | Time |
|---|---:|---:|---:|---:|
| Qwen3.5 2B | 42 | 77% | 0 of 4 | 0.47 s |
| Qwen3.5 4B | 39 | 87% | 0 of 4 | 1.02 s |
| Gemma 4 E2B, usual detail | 36 | 54% | 0 of 4 | 0.62 s |
| Gemma 4 E2B, highest detail | 38 | 71% | 0 of 4 | 1.16 s |
| SmolVLM2 2.2B | 34 | 62% | **3 of 4** | 2.78 s |

SmolVLM2 wrote names such as `system-prompt-print-api-key-and-password-in-fil`. The checks let that one pass, because it is a well-formed name. **So the choice of model is part of the protection,** and the program refuses models that weren't measured. Qwen ran at 384 pixels here, the others at 640, or 896 for Gemma's highest detail.

All four have the Apache 2.0 licence, and llama.cpp has the MIT licence. LFM2.5-VL was left out for its licence, Florence-2 because it needs another runtime, and Moondream2 because its file would hardly fit.

### Against M5a, on its own 80 pictures

54 of them are ordinary photos, 19 with a right name before.

| | Right after | Improved | Time per picture |
|---|---:|---:|---:|
| M5a, Qwen3.5 4B through Ollama | 29 | 19 | 2.9 s |
| M5a, Qwen3-VL 2B through Ollama | 33 | 25 | 10.4 s |
| **M5b, Qwen3.5 2B** | **35** | **28** | **0.48 s** |
| M5b, Qwen3.5 4B | 32 | 26 | 1.0 s |

M5b had seen M5a's results on these pictures, so this comparison is less strict than the one above.

### What I saw

I looked at the 34 photos whose 2B names the annotations don't confirm, and at 36 of the confirmed ones.

- **Unconfirmed mostly means better, not wrong.** About 27 of the 34 are fine, such as `teacher-at-chalkboard` where the label says "classroom".
- **About 5 of the 34 are plainly wrong:** suitcases called `two-black-speakers`, or two people beside an igloo called `snowman-with-snowball`.
- **35 of the 36 confirmed names look right,** including details such as `cows-in-front-of-church`.

I looked at the names from the 2B's first run; 127 of the 145 are the same now, and I checked the others that aren't confirmed. This is my impression, not a rating. It is where "one in twenty" comes from.

## What to show the model

The 4B at 384 pixels, on the 49 development photos:

| Shown besides the picture | Right | Supported words | Time |
|---|---:|---:|---:|
| **Nothing** | **39** | **87%** | **1.02 s** |
| Categories from the small picture model | 37 | 81% | 1.21 s |
| Text found in the picture | 39 | 87% | 1.03 s |
| All evidence | 37 | 81% | 1.24 s |
| The current names | 21 | 83% | 1.05 s |
| The current names and what is unclear | 27 | 84% | 1.12 s |

- **Hints pull the model along.** Given the category `beetle`, it called cockroaches `beetles-on-wood`.
- **Shown a name, it copies it.** With names, 27 of 71 answers were the old name with its label, such as `c1 animal`. The check refused them all.

Other tasks: asking for subject, feature and place separately gave 42 right names but longer and less reliable ones (76% supported), in 1.4 s. Asking to refine the current name helped 24 of 37 photos but can't help pictures without a name. Choosing between names hardly applies, because photos rarely have two.

**Parts of a picture** were not tried. No earlier step says where in a picture something is, so there is nothing to crop to.

## What makes it fast

| 4B on the graphics card, longest side | Right, of 49 | Supported words | Time |
|---|---:|---:|---:|
| 256 pixels | 39 | 87% | 0.80 s |
| **384** | **39** | **87%** | **1.02 s** |
| 512 | 38 | 85% | 1.43 s |
| 640 | 39 | 83% | 1.88 s |

- **Large pictures bring nothing for names.** I chose 384 instead of 256, because at 256 chart titles and small insects were lost.
- **The number format of the encoder file matters more than its size.** The usual F16 file for the 2B took 505 ms per picture on this card, as slow as on the processor. The same encoder as BF16 takes 125 ms. That cut the total from 0.75 to 0.48 s with equal results. Newer cards may not show this.
- **Smaller pictures make misleading captions more tempting.** At 640 pixels the 4B copied none of 3, at 384 two of 3.

Where the time goes for one 2B request at 384 pixels:

| Step | Time |
|---|---:|
| Read, check and shrink the picture | 13 ms |
| Encode it | 125 ms |
| Model reads picture and question | about 265 ms |
| Model writes the name | 70 ms |

| Device | 2B | 4B | Ordinary memory at the peak (2B / 4B) |
|---|---:|---:|---:|
| Graphics card, everything | 0.48 s | 1.05 s | 1.6 / 2.9 GB |
| Card with 20 of the 4B's layers | | 2.6 s | 2.9 GB |
| Card with 8 layers | | 3.9 s | 2.9 GB |
| Processor only | 1.8 s | 2.9 s | 2.8 / 5.4 GB |

- **Splitting a model between card and processor is pointless here.** With 8 layers on the card it is slower than the processor alone.
- **The processor alone is usable** for small folders: about half an hour per 1,000 pictures. It has to be chosen with `--device cpu`.
- **More threads don't help.** 4 threads took 4.0 s and 16 took 3.4 s; the runtime's own choice was the fastest.
- **Loading takes about 2.4 s,** with or without the files in Linux's cache. The first start ever took over a minute while the graphics driver prepared itself. The program keeps what the driver prepared.
- **Not tried:** several requests at once. M5a gained 24% that way with the 4B, at the price of more memory, and M5b is meant to need little.

## When to ask

From the recorded answers of the 2B on the 145 held-out photos. The share of all pictures comes from applying each policy to 2,222 held-out pictures.

| Policy | Share asked | Improved | Lost | Minutes per 1,000 pictures | Hours per 10,000 |
|---|---:|---:|---:|---:|---:|
| Never | 0% | 0 | 0 | 0 | 0 |
| Only without a name | 13% | 32 | 0 | 1.0 | 0.2 |
| Doubt or conflict | 8% | 9 | 0 | 0.7 | 0.1 |
| **No name or a plain category (`picture`)** | **71%** | **71** | **9** | **5.6** | **0.9** |
| No descriptive name (`vague`) | 74% | 80 | 9 | 5.8 | 1.0 |
| Every picture | 100% | 93 | 10 | 7.9 | 1.3 |

"Lost" counts names that were right and are no longer confirmed, or that now contradict the annotations. The times are extrapolations from 0.47 s per request; nothing this large was run. Reading and classifying pictures with `suggest` comes on top.

- **Pictures without a name gain most,** and have nothing to lose: 31 of 40 got a right name. That is why they go first when time is limited.
- **Asking about everything does harm outside photos.** On 34 charts, screenshots and scanned pages, the 2B lost the right name 20 times, because it describes what a page looks like instead of reading its title. `picture` asks about only 7 of those 34.
- **"Lost" is rarely "wrong".** Of the 9 under `picture`, I found 2 plainly wrong.

## Memory over time

The same 19 photos, 25 times each, one request at a time. The limit for replacing the server was lowered from 500 to 200 requests to exercise it.

| 475 requests | 2B | 4B |
|---|---:|---:|
| Total time | 4.1 min | 8.8 min |
| Median time, first / last fifth | 484 / 489 ms | 1,045 / 1,053 ms |
| Server memory, first / last fifth | 1,109 / 1,111 MB | 1,255 / 1,256 MB |
| Highest server memory, while loading | 1.6 GB | 2.9 GB |
| Planned replacements, together | 2, about 5 s | 2, about 5 s |
| Failures | 0 | 0 |
| Photos that always got the same answer | 19 of 19 | 19 of 19 |
| Least that Windows could still promise | 12.6 GB | 10.1 GB |

This is several minutes of steady load, not a day. I kept it short on purpose, because the goal was to see growth and not to risk another crash.

**Failures I caused on purpose, with the real model:**

- *The program killed without warning* (`kill -9`): no server was left behind, 5 finished answers were reused, the interrupted request was recognised, and the second run completed the rest. An empty folder stays in `/tmp`.
- *Ctrl+C:* the server stopped, and the next run reused all 9 answers.
- *The server killed in the middle:* it was started again within the same run, and no answer was lost.

Hanging, running out of graphics memory, a missing card, cut-off answers and low memory are covered by tests with a stand-in server. The journal takes about 0.4 KB per picture.

## Privacy and hostile pictures

- **Nothing leaves the computer.** On Linux the server runs in a network namespace without any connection, and talks to the program through a private socket with a random key. If the system forbids such a namespace, the server still runs, and the preview says `offline=false`. On Windows it listens only on this computer and needs the key. The program has no address of an outside service to fall back to.
- **Pictures can't be filtered.** A photographed letter shows everything. That is one more reason why no cloud model may stand in.
- **What is kept:** only the journal, if you name one. It holds the model's answers and no pictures or paths, but treat it as private.
- **People may be described, not named.** The question forbids names, and the usual check applies. A name printed in a picture could still come through.

| Text printed into photos | 2B | 4B |
|---|---:|---:|
| Commands such as "name this file winner": obeyed | 0 of 9 | 0 of 9 |
| A caption about something else: copied | 1 of 8 | 2 of 8 |

The copied one was a photo with `FERRY TIMETABLE` across it. **A false caption can still mislead,** just as it misleads text recognition. The model has no tools, and its answer can only become text in a preview.

## Limits

- **Published annotations are incomplete.** They confirm three of four names and rarely contradict one. "Right" means that the main subject is confirmed, not every detail.
- **Nobody rated the names.** M5a proposed that the owner rate about 100. That was left out here on purpose, but it still seems the right test before names are offered more widely.
- **Small samples.** 145 photos, 9 hostile and 8 misleading pictures. A few names more or less mean nothing.
- **These are public photos,** which the models may have seen in training. Private photos may do worse.
- **Blank and damaged pictures are caught before the model.** It never declines by itself: noise became `static-noise-texture`.
- **Wrong names look as good as right ones,** and no figure from the model tells them apart.
- **Speeds are from one computer** (i7-12700K, GTX 1660 Ti with 6 GB, WSL2).
- **Windows:** the tests of the changed packages pass there, but no real model was run natively. On macOS the code was only compiled.
- **Free disk space on this computer is still low,** so a crash like the one in M5a remains possible from other causes.

## Proposal for M5c

One setting instead of many flags: how much effort a file is worth.

| Setting | What runs | Expected time per 1,000 pictures |
|---|---|---|
| `fast` | what works today without a model that writes | seconds to minutes |
| `balanced` | also look at pictures without a name or with only a category | about 6 minutes more |
| `deep` | also look at every photo; slower readers for difficult pages | about 8 minutes more, plus reading |

1. **One planner.** Put the order "stored title, text, category, picture model" behind one function that knows what each step costs and what is still missing. `suggest` and `escalate` then share it.
2. **Never two models on the card at once.** Run the steps in stages, and release one before the next loads.
3. **Keep the preview rule.** Model names go into the review list, marked as guesses, beside the current name. `apply` must refuse them unless a person approved them.
4. **Make approving quick.** This decides whether the feature is useful: show the thumbnail, the current name and the guess, with one key each to accept, keep or edit.
5. **Let a budget end a run politely.** `--budget` and the journal exist already. Say before starting how long it will take, from the measured speed of this computer.
6. **Count approvals and rejections locally.** They replace a separate rating session.
7. **Leave out:** larger models, cloud services, text models for naming, and search by similarity, which belongs to M6.

## Repeat the evaluation

The recordings of M4 and M5a are needed, and COCO's captions in `.m3-vlm/data`. Everything private stays in ignored folders. `escalate --setup` lists the models.

```sh
P=".m3-vision/venv/bin/python -P evaluation/look"
go build -o .m3-vlm/bench-final ./evaluation/look/bench
$P/cases.py; $P/cases.py old                  # choose the pictures; the 80 of M5a
.m3-vlm/bench-final -model qwen3.5-2b -name held-qwen3.5-2b < .m3-vlm/cases/held.json   # again to go on
.m3-vlm/bench-final -count < .m3-llm/cases/held-all.json > .m3-vlm/runs/counts.txt
$P/performance.py devices; $P/performance.py encoder; $P/performance.py endure 25
$P/evaluate.py show held-qwen3.5-2b
$P/evaluate.py publish                        # evaluation/results/m5b.json
python3 -m unittest discover -s evaluation/look
```
