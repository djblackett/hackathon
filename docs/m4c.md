# M4c · Naming files from all evidence together

**Combining the evidence beats using any one source, mainly on pages with text.** On 509 held-out pages, the first suggestion is right for 344 (68%), against 306 (60%) with M4b.1 alone. Misleading first suggestions fell from 18 to 10. For plain photos the gain is small: without words or stored details, a picture still gets a category such as `castle`.

- **The stopping rule matters most.** Stopping at the first available name gets 43 of 509 pages right. Stopping when a name is good enough gets 344, the same as running everything.
- **Good names are kept.** None of the 250 native M3a files got a different first name, so earlier ratings still apply to them.
- **Each name now says how specific it is.** Names marked "specific" were right 83% of the time, "descriptive" 40%.
- **Batch names no longer depend on timing.** Two identical runs of the old client gave 135 of 1,059 files different suffixes. The new client gives none.
- **No new model.** RF-DETR Nano chooses the main subject a little better, but not by enough to require a second download.
- **Everything is opt-in and preview-only.** Default names, plans and reports are unchanged, apart from the collision suffixes above.

Nobody rated these names. The figures compare them with headings and labels published with the datasets.

[Results](../evaluation/results/m4c.json) · [M4b.2](m4b-2.md) · [M4b.1](m4b-1.md) · [M3.5](m3.5.md)

## Try it

```sh
go run ./cmd/recovername suggest ./recovered                     # stored and decoded evidence only
go run ./cmd/recovername suggest --ocr --vision ./recovered      # recognise where it could help
go run ./cmd/recovername suggest --ocr --vision --goal descriptive ./recovered
go run ./cmd/recovername suggest --ocr --vision --json ./recovered   # all evidence; treat as private
go run ./cmd/client --explain page.png --local-ocr --local-vision --fused-naming
go run ./cmd/recovername list-review --fused-naming --all plan.json  # uses the evidence saved in a plan
```

`--ocr` needs Tesseract and `--vision` needs the M4b.2 model. Without either, the rest still works. The command writes nothing.

| Goal | Suggests |
|---|---|
| `recovery` (default) | the best supported name, even a plain category |
| `descriptive` | nothing when only a category is supported |
| `specific` | also adds a date the file states, if the sources agree on it |

## What the audit found

| Fault before M4c | Now |
|---|---|
| Any name, however poor, stopped the search | the search stops when the name is good enough |
| Text and pictures hid each other: `zortrax` lost "printer", `printer` lost "Zortrax" | joined when words and thing belong together |
| Five clear words anywhere beat a confident look | words in a scene count as scenery |
| Labels between 0.6 and 0.8 were dropped | they can confirm a name, never make one |
| In mixed PDFs, a covering note beat the scanned report's title | a title that only introduces the rest is a category |
| A stored title was never checked against the picture | a disagreement lowers confidence and is shown |
| Headings were chosen mostly by size | position, layout and wording count too |
| Private numbers and camera defaults such as `DSCN2067` could become names | withheld, with the reason but not the value |

## How it works

```
decode file ─► fuse ─► good enough? ─► name, level, confidence, reasons
                ▲            │ no
                └── look ◄───┤  recognise the picture, about 25 ms
                └── read ◄───┘  recognise text, about 500 ms
                             └─► nothing left to run: unresolved case
```

**Evidence.** `evidence.Item` extends the M3.5 `Fact` with a channel, strength, place in the file, method and version, and a reason when it must not appear in a name. Each source keeps its own measure in words, such as "8 of 9 words reliable". These are never treated as comparable probabilities. Strength is only weak, fair or strong, set by rules for each source.

**Fusion** ([fuse.go](../internal/naming/fuse.go)) has fixed rules and no learned weights. Every part of a name needs its own evidence:

- **Agreement** counts only between channels that can fail separately. An image model can read large words, so on a page its label does not confirm the title.
- **Joining** needs a reason. A maker and model go with a thing that usually carries a name, such as a printer. An issuer goes with a kind and a date.
- **Contradiction** is judged only between a stored title and a confident look at the same kind of thing.
- **Damage** lowers confidence but not specificity.

**Four things stay separate:**

| | Meaning |
|---|---|
| Level 0–3 | unidentified, category, descriptive, specific |
| Confidence | high: sources agree; medium: one good source; low: weak, damaged or disputed |
| Shares | how many other files in the run got the same name |
| Next step | whether more evidence is worth its cost |

**Page titles** ([layout.go](../internal/ocr/layout.go)). Size, position, capitals, centring, space around a line and title words count for a line. Form fields, instructions, addresses, mid-sentence breaks, repeats and unreliable letters count against it. Wrapped titles are joined. The M4b.1 selection is frozen and still feeds the older previews.

**Order.** Pictures are looked at first, because that costs little and shows whether text matters. Text is then read unless the picture is a scene where words are only scenery. PDFs go straight to the M4b.1 survey, which renders a page only when needed.

## Results

All methods were replayed on the same recorded evidence. I set the rules on tuning data and froze them before recording the held-out sets, which I scored once. I had already seen how often M4b.1 fails on them. The real command gave the same names and steps as the replay on 406 sampled files.

### Pages with a known heading (509 held out)

| Method | First name right | Right in first three | Right anywhere | Misleading first name |
|---|---:|---:|---:|---:|
| M3.5, no recognition | 6 | 6 | 6 | 61 |
| M4b.1 text recognition | 306 | 378 | 397 | 18 |
| M4b.2 | 306 | 378 | 397 | 18 |
| First source that says anything | 266 | 266 | 266 | 69 |
| **Fusion, everything run** | **344** | **399** | **410** | **10** |
| **Fusion, stop when good enough** | **344** | **399** | **410** | **10** |
| Fusion, stop at any name | 43 | 45 | 45 | 81 |

"Right" allows for an added date, reference or kind, for every method alike. "Misleading" means that under half of the words are on the page. Fusion fixed 43 first names and broke 5.

| Group | M4b.1 | Fusion | Files |
|---|---:|---:|---:|
| PDFs | 46 | 56 | 67 |
| English forms | 12 | 20 | 45 |
| French forms | 13 | 17 | 33 |
| Receipts | 12 | 13 | 30 |
| Altered pages | 183 | 198 | 294 |
| Documents and screenshots | 40 | 40 | 40 |

Most of the gain is ranking: the right title was already among the candidates. The right title is missing from the candidates for 99 pages, down from 112. For receipts, slightly fewer lists contain the right name (16, down from 17).

**Level predicts correctness better than confidence:**

| | Right / files |
|---|---:|
| Specific | 286 / 343 (83%) |
| Descriptive | 58 / 146 (40%) |
| Category | 0 / 20 |
| Medium confidence | 324 / 461 (70%) |
| Low confidence | 20 / 48 (42%) |

### Pictures (2,222 held out)

| | M4b.2 | Fusion |
|---|---:|---:|
| Label right / wrong, where checkable | 890 / 51 | 1,018 / 53 |
| Label can't be checked | 736 | 787 |
| Label joined with words | 0 | 156 |
| Named only by words, on an ordinary photo | 51 | 20 |
| No name | 284 | 281 |

The extra right labels are mostly kinds such as `chart` added to a title that stood alone before. **Recognition itself did not improve**, and 1,357 of these names are still plain categories.

### Earlier coverage sets

| Set | Files | No name: M3.5 → M4b.2 → M4c | Descriptive or specific: M4b.2 → M4c |
|---|---:|---|---|
| WebP | 40 | 40 → 5 → 5 | 11 → 11 |
| Public web pictures | 300 | 293 → 69 → 69 | 79 → 64 |
| Extensionless files | 250 | 73 → 38 → 40 | 185 → 185 |
| PDFs | 32 | 5 → 5 → 5 | 27 → 27 |

On the web pictures, fewer names are descriptive because stray words such as a camera model or a menu item no longer count. I can't say how many were useful, because nobody rated them. The two extra unnamed files had only a weak or generic word.

### Controlled cases (56 generated files)

I used these while building, so they show behaviour and are not a test.

| Case | M4b.2 | Fusion |
|---|---:|---:|
| Object with its model printed on it | 0/10 | 3/10 |
| Scene with a sign in the background | 3/8 | 5/8 |
| Page with a prominent line that is not its title | 8/8 | 8/8 |
| Application window | 5/8 | 5/8 |
| Stored title that the picture contradicts, marked doubtful | 0/8 | 4/8 |
| Stored title that the picture supports | 6/6 | 6/6 |
| Damaged photo or page, marked doubtful | 1/8 | 8/8 |

Six of the seven missed model numbers were never read: the survey saw no text, or Tesseract returned nothing usable. In the seventh, the model was found but not joined to the object.

### Cost

Reads requested, out of all files:

| Rule | 2,222 pictures | 649 documents | Quality |
|---|---:|---:|---|
| Everything | 2,222 | 649 | reference |
| **Look first, stop when good enough** | **1,014** | **594** | same |
| Read first, stop when good enough | 2,214 | 649 | same, within 2 pages |
| Stop at any name | 290 | 89 | 43 of 509 pages right |

On pictures this saves 40% of the time spent on text recognition; on documents 1%. The survey in M4b.1 already skips the cheapest cases.

| Real run, 159 mixed files, 6 workers | Seconds | Processor seconds |
|---|---:|---:|
| Good enough, GPU | 14.0 | 88 |
| Good enough, CPU only | 15.4 | 152 |
| Everything, GPU | 14.5 | 88 |
| Pictures only, GPU | 2.2 | 10 |
| Text only | 13.3 | 76 |

**On mixed files, routing saves only 4% of the time.** Text recognition dominates and still has to run for the pages. A GPU barely helps here. One run each, i7-12700K and GTX 1660 Ti under WSL2.

## Would a detector help?

I replayed the cached RF-DETR Nano output on the held-out pictures:

| Rule | Right | Wrong | Names the largest COCO object |
|---|---:|---:|---:|
| As shipped | 1,057 | 58 | 145 of 303 |
| Drop a thing the detector can't find | 1,041 | 40 | 141 |
| **Prefer the largest thing both see** | **1,125** | **47** | **165** |
| Add a second label from the shipped model | 1,059 | 60 | 145 |
| Add a second large thing the detector sees | 1,083 | 67 | 145 |

**Knowing the size of things does improve the choice of subject**, by 3% of pictures. That is real but small, and it costs a 108 MB model and another pass. It would suit an optional add-on. The shipped model almost never accepts two things in one picture, so names with several subjects need a detector: of the second things it added, 72 were right, 10 wrong and 92 can't be checked.

## Same names every time

The client used to give out collision suffixes in the order in which workers finished. It now works in three phases: analyse all files in parallel, assign names one by one in input order, then publish in parallel. Reports, plans, undo, verification and the refusal to overwrite work as before. Three effects are new:

- **Cancelling during analysis publishes nothing.** Before, finished files were already copied.
- **With `--rename`, a name that another file is about to leave counts as taken.** Before, that depended on timing.
- **On Windows and macOS, names that differ only in case now collide while planning**, not while publishing.

## Unresolved files, and a proposal for M5

`naming.Escalate` describes each file that local evidence can't settle. It holds the reason, up to five candidates, up to twelve pieces of evidence, conflicts, what is missing, whether a cheaper local step remains, and privacy warnings without the values. It is data only: nothing is sent or run.

| Gap | Least help needed | Needs the file? |
|---|---|---|
| `unclear-subject`, `close-call`, `contradiction` | choose among the candidates | no |
| `illegible-text` | read the picture | yes |
| `category-only`, `unknown-picture` | describe the detail | yes |
| `damaged-file`, `private-only` | a person | yes |

In the mixed run of 159 files, 93 were unresolved: 49 category only, 24 unclear subject, 8 unknown picture, 6 illegible, 4 close calls and 2 damaged.

**Proposed order for M5:**

1. **Choose, don't write.** Give a small local text model the candidates and evidence, and let it only pick one or none. It needs no picture, and the answer can be checked against the evidence. The measurable ceiling: on 66 of 509 pages the right name is offered but not first.
2. **Transcribe** with a stronger local reader for illegible text, through the existing `--ocr-command`.
3. **Describe** with a local vision-language model, only for categories and unknown pictures. Every word needs a check, because such models invent details.
4. **Ask a person**, grouped by gap, for the rest.

Cloud processing should stay a separate opt-in with its own consent. Any record with a privacy warning should stay local.

## Limits

- **No human ratings.** Matching a published heading is not the same as being a useful filename.
- **Rules are set by hand** on English and French pages and may not suit other layouts or languages.
- **"High" confidence is untested.** It never occurred on the held-out pages, because they have no second source.
- **Contradictions are found only for the 367 known words**, and only between things of the same kind. A picture of a cat does not contradict "Castle courtyard".
- **Image models read text.** A sign reading "Fresh coffee here" on a car park made the model report a shopfront.
- **The privacy filter uses patterns.** It misses names of people and unusual number formats. Review names before sharing them.
- **M4b.2 weaknesses remain**, such as application windows seen as forms.
- **Not tested:** macOS beyond compiling, a GPU on native Windows, and text recognition on native Windows.

## Repeat the evaluation

The corpora of M4b.1 and M4b.2 are needed. Files, recordings and models stay in ignored folders.

```sh
go build -o .m3-fusion/bin/recovername ./cmd/recovername
go build -o .m3-fusion/bin/probe ./evaluation/fusion/probe
.m3-ocr/venv/bin/python evaluation/fusion/fixtures.py       # needs the recorded tuning run
.m3-fusion/bin/recovername vision --ocr --always --json FILES > run.json
.m3-fusion/bin/probe < run.json > run.names.jsonl
.m3-vision/venv/bin/python -P evaluation/fusion/evaluate.py run      # about a minute
.m3-vision/venv/bin/python -P evaluation/fusion/evaluate.py publish
python3 evaluation/fusion/test_fusion.py
```
