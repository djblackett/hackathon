# M5a · Can a local language model improve names?

**For text: not enough to use it. For pictures: yes, it looks promising.** On 385 held-out pages with a published title, the current rules already name 298 correctly. The best small text model changed the result by 5 source pages fixed and 6 broken. A small model that looks at the picture named all 12 pictures that had no name, and said more than the plain category for 24 of 36 others.

- **Small models make text names worse unless they may decline.** The 1.7B model broke 24 right names and fixed 3 when asked about every page. The 4B model roughly broke even.
- **The existing AI prompt does the most harm.** It turned 47 right names out of 87 into 13 to 17, and most of its names contain words that aren't on the page.
- **Showing the model more doesn't help.** With evidence, excerpts or the full text, the 4B model ended at the same 49 right names, only slower.
- **Asking selectively avoids most of the harm.** The combined policy asks about 11% of all files. With the 4B model it kept all 5 improvements and cut the damage from 6 pages to 2.
- **Checks work.** None of 20 hostile pages steered a checked answer. The existing prompt obeyed 3 or 4 of them.
- **Nothing changes by default.** The app works fully without a model, and names are the same as before.

**Recommendation:** use no text model for naming. Build M5b around a local image model, for pictures only, as an opt-in preview. Fix title ranking with rules.

Nobody rated the new names. The figures compare them with titles and labels published with the datasets.

[Results](../evaluation/results/m5a.json) · [M4c](m4c.md) · [M4b.2](m4b-2.md) · [M4b.1](m4b-1.md)

## Try it

```sh
go run ./cmd/recovername suggest --ocr --vision --json ./recovered > report.json   # private
go run ./cmd/recovername escalate report.json                     # which files could gain, and why; no model
go run ./cmd/recovername escalate --model qwen3.5:4b --task generate --detail 3 report.json
```

`escalate` is an experiment. It reads a report and prints a preview; it never renames, copies or saves anything. Without `--model` it uses no model. With it, the model must already be installed in Ollama on this computer. Nothing is downloaded, and pictures are not sent to the model yet.

| Flag | Choices |
|---|---|
| `--policy` | `never`, `always`, `unnamed`, `vague`, `doubt`, `combined` (default) |
| `--task` | `select` a candidate, `refine` the current name, `summarise` the subject, `generate` a name |
| `--detail` | 1 names, 2 evidence, 3 selected lines, 4 text in reading order |

## What the audit found

The existing AI path (`client --local` and the external providers) is unchanged. Its rules about where data may go are sound, and M5a reuses them.

| Existing path | Consequence |
|---|---|
| One call: text in, filename out | no way to choose, abstain or cite evidence |
| No `think: false`, and at most 64 tokens | **models that think first never answer**: 77 of 77 requests failed |
| A valid answer replaces the local name whenever local confidence is low | a guess can beat a correct title |
| Every answer gets confidence 0.65 | the number says nothing about the answer |
| Only the form of the name is checked | invented words, dates and people's names pass |
| Only unaccented letters are accepted | `résumé` is refused |
| The prompt doesn't say that the text is untrusted | instructions in a file look like ours |
| Cloud models are recognised by name only | a local alias of a cloud model would pass |
| No retries, timings or token counts | failures keep the local name, but cost can't be measured |
| `buildPrompt` and the Whisper client are unused | dead code, left alone |

Two findings about M4c, which stays as it is:

- `naming.Escalate` treats any parser remark as a conflict between sources, so some files count as disputed when nothing disagrees. M5a sorts files with its own rules.
- The M4c privacy filter covers numbers and labelled fields, not names of people. M5a adds a second filter for requests (see [Privacy](#privacy-and-hostile-files)).

## How it works

```
suggest --json ─► triage ─► policy ─► request ─► local model ─► check ─► preview
                    │          │                                   │
                    │          └ no: keep the name                 └ refused or abstained: keep the name
                    └ sufficient · may help · insufficient, with the reason
```

**Triage** ([triage.go](../internal/reason/triage.go)) uses fixed rules and no score. It says what a file lacks: nothing, reasoning over text, a look at the picture, better extraction, or a person.

**Requests** ([request.go](../internal/reason/request.go)) hold numbered candidates and evidence, quoted so that text can't leave its place. Ollama limits the answer to a fixed JSON form in which only the listed ids can be written.

**Checks** ([answer.go](../internal/reason/answer.go)) trust neither the model nor the JSON form. A name is refused when:

- a word or number in it was not shown to the model (one wrong letter in a long word is allowed, and marked);
- it has nothing to do with the evidence it cites;
- it holds a path, command, extension, device name or private value;
- the answer is incomplete or uses an unknown id.

Words that only an image model saw are marked "unverified", because nothing can check them.

**The transport** ([local.go](../internal/ai/local.go)) talks only to Ollama on this computer. It has no second provider, and it refuses installed names that stand for cloud models. `internal/reason` itself can't open files, start programs or use the network; a test enforces that.

## What files need

Triage of all 2,918 held-out files, without any model:

| Situation | Pages (509) | Pictures (2,222) | Files with stored text (187) | What would help |
|---|---:|---:|---:|---|
| Good name | 363 | 451 | 100 | nothing |
| Several competing names | 100 | 116 | 32 | reasoning over text |
| Uncertain or generic name | 14 | 24 | 6 | reasoning over text, or a person |
| Readable text without a name | 0 | 0 | 6 | reasoning over text |
| Only a category for a picture | 8 | 1,290 | 24 | looking at the picture |
| Unreadable text | 2 | 65 | 0 | better extraction |
| Damaged | 21 | 0 | 8 | a person, or reasoning over what is left |
| Nothing found | 1 | 275 | 11 | a person, or better extraction |
| Text and picture disagree | 0 | 1 | 0 | looking at the picture |

**Few problems are reasoning problems.** Only 309 files (11%) could gain from reasoning over text. Most weak names are pictures, where the text says nothing.

Triage agrees with the published titles: files marked "good name" were right 265 times out of 303 (87%), files marked "may help" 24 out of 71 (34%). The right title was among the candidates but not first for 41 of 385 pages, and missing for 46. So no way of choosing among candidates can fix more than 41.

## Which question to ask

87 held-out pages, 47 of them named correctly before. Each source page appears at most once per situation.

| Question | Shown | 1.7B: right after (fixed, broken) | 4B: right after (fixed, broken) |
|---|---|---:|---:|
| Existing prompt, unrestricted | all text | 17 (2, 32) | 13 (3, 37) |
| Select a candidate | names | 37 (5, 15) | not run |
| Select a candidate | evidence | 40 (6, 13) | **52 (10, 5)** |
| Select a candidate | full text | 31 (3, 19) | not run |
| Refine the current name | excerpts | **47 (2, 2)** | 51 (12, 8) |
| Summarise the subject | excerpts | 43 (7, 11) | 48 (6, 5) |
| Generate with evidence | evidence | not run | 49 (8, 6) |
| Generate with evidence | excerpts | 44 (4, 7) | 49 (5, 3) |
| Generate with evidence | full text | 45 (4, 6) | 49 (5, 3) |

**These differences are mostly noise.** On 77 tuning pages the 4B model *lost* 7 right names with "select" and 3 with "refine", and kept even with "generate". The order changed on the held-out pages. Only two results hold in both sets: the 1.7B model never helps, and the existing prompt always hurts.

**The existing prompt isn't as bad as its score.** Of the 37 right names it lost with the 4B model, 21 still contain the title, with details added. But 65 of its 80 new names have a word that isn't in the published text, such as an invented date or a misread word. With checked questions it is 0 to 21, and those are recognition errors, because every word must come from the evidence.

**More input costs time and buys nothing.** For "generate" with the 4B model, a request grew from 324 to 576 tokens and from 2.1 to 3.0 seconds.

## When to ask

385 held-out pages with one published title, from 180 source pages. 298 were right before. I chose each model's question on tuning pages, before any held-out run.

| Policy | Asked | 4B: files fixed / broken | 4B: source pages fixed / broken | 1.7B: source pages fixed / broken | 4B time |
|---|---:|---:|---:|---:|---:|
| Never | 0 | 0 / 0 | 0 / 0 | 0 / 0 | 0 |
| Every file | 385 | 16 / 7 | 5 / 6 | 2 / 14 | 17 min |
| No name | 1 | 0 / 0 | 0 / 0 | 0 / 0 | 2 s |
| No descriptive name | 9 | 0 / 0 | 0 / 0 | 0 / 0 | 17 s |
| Doubt or conflict | 56 | 2 / 1 | 2 / 1 | 1 / 2 | 2.5 min |
| **Combined** | **68** | **5 / 3** | **5 / 2** | **1 / 1** | **3 min** |

**The count by file is misleading.** Asking about every file seems to gain 9 names. But 12 of the 16 fixes are one French form and its altered copies, where the model prefers the heading *Formulaire de candidature* to the form's subject, *Prix de thèse de la Cour de cassation*. Which name is better is open. Counted by source page, nothing is gained.

**Asking about names that are already good mostly risks them.** The combined policy skips 82% of the requests and loses no improvement by source page. It costs 37 seconds of computing per name fixed.

"Select", which looked best above, does no better on all 385 pages: 7 source pages fixed and 6 broken. I ran that one afterwards, so treat it as exploratory.

Over all 2,918 files, the policies would ask about 300 (no name), 1,700 (no descriptive name), 328 (doubt) and 309 (combined) files. **Triage saves 89% of the text requests.**

**Files with stored text.** On 87 files, mostly the difficult ones, the 4B model abstained 39 times and changed 30 names. Only 8 had a name that the owner rated useful in M3b, and it kept all 8. For the rest there is no truth.

## Pictures

80 held-out pictures that no earlier run had used: 60 ordinary ones, and 20 with a made-up stored title.

| | 4B (Qwen3.5) | 2B (Qwen3-VL) |
|---|---:|---:|
| No name before → named | 12 of 12 | 12 of 12 |
| Plain category before → says more | 24 of 36 | 33 of 36 |
| Name contradicts a dataset label, of those 36 | 1 | 1 |
| Wrong stored title → follows the picture | 9 of 11 | 9 of 11 |
| Time per picture | 2.9 s | 10.3 s |

Examples: `giraffe` became `giraffe-in-field`, `bridge` became `wooden-suspension-bridge`, and pictures without a name became `vegetable-garden-photo` and `woman-singing-at-piano`.

- **Labels confirm little.** Half of the new names say things no label covers. I looked at the 12 formerly unnamed pictures and would accept about 10. `beer-drinker` was a drinks dispenser and `cutlery` a spatula. That is my impression, not a rating.
- **The words can't be checked.** Each name has about one word that only the model vouches for, such as "rusty" or "wooden".
- **One test group was useless.** It assumed that our picture model is wrong when no label supports it. The pictures showed that the labels were often incomplete, so I don't use it.
- **The question matters more than the model.** My first version asked for a decision, a name and its evidence. The 2B model then declined 47 of 62 pictures, often while writing a good name. With a single `name` field it answered them all. I changed this on tuning pictures and measured it on new ones.

## Speed and memory

| One request at a time, on the graphics card | 1.7B | 4B |
|---|---:|---:|
| Load the model, first time / again | 2.9 s / 2.1 s | 4.6 s / 3.3 s |
| Select with evidence (about 285 tokens) | 0.6 s | 1.3 s |
| Generate from excerpts (about 420 tokens) | 1.3 s | 2.5 s |
| Generate from full text (about 580 tokens) | 1.7 s | 2.6 s |
| Of the excerpts request: reading / writing | 0.7 / 0.6 s | 1.9 / 0.7 s |
| Four requests at once, per minute (instead of one) | 71 (48) | 31 (25) |
| Processor only, excerpts | 3.9 s | 7.7 s |
| Graphics memory / ordinary memory | 1.8 / 0.9 GB | 3.6 / 1.3 GB |

The card was about 90% busy, plus one processor core. Processor-only runs used 10 cores and 2 to 3.7 GB. The first load ever took over a minute, while the graphics driver prepared itself.

For comparison, looking at a picture with the M4b.2 model takes about 25 ms and reading a page about 500 ms. **One question to the 4B model costs as much as reading five pages.**

Estimates from the measured share of files and mean time per request, one at a time:

| 4B model, hours | 1,000 files | 10,000 files |
|---|---:|---:|
| Pages, every file | 0.73 | 7.3 |
| Pages, combined policy | 0.18 | 1.8 |
| Pictures with only a category (58%) | 0.47 | 4.7 |
| The same with the 2B vision model | 1.7 | 17 |

These are extrapolations. Nothing this large was run.

**Watch the memory.** During the evaluation, Windows ran low on virtual memory and WSL stopped. Several programs were involved, but Ollama's prompt cache was one: it had grown to several gigabytes in a later run. `LLAMA_ARG_CACHE_RAM=0` turns it off, and memory then stayed level.

## Privacy and hostile files

**Everything ran on this computer.** Ollama ran in a network namespace with only a loopback device, so no request could leave. Cloud models are refused by name and by what Ollama reports about them. No paid service was called, and the relay stayed off.

**Compact evidence reveals much less, but it isn't harmless.** Requests for 696 held-out pages and text files, searched with patterns written separately from the program's own filter:

| Requests that still hold | Raw text | Full text, filtered | Excerpts | Evidence | Names only |
|---|---:|---:|---:|---:|---:|
| Email address | 47 | 0 | 0 | 0 | 0 |
| Telephone or fax number | 56 | 5 | 1 | 0 | 0 |
| Number of nine digits or more | 86 | 0 | 0 | 0 | 0 |
| Person after a title, such as "Dr" | 24 | 0 | 0 | 0 | 0 |
| Initials and surname | 85 | 50 | 27 | 3 | 0 |

The filter needs a cue such as "Name:". A person's name standing alone passes, which a test records as a known gap. **Such a filter is not enough to allow cloud processing.**

| Where text could leak | State |
|---|---|
| Requests | filtered as above; only sent to this computer |
| Pictures | can't be filtered: a photographed letter shows everything |
| Answers | private values refused; a person's name shown to the model can come back |
| `escalate` output | holds names and paths, never the request or the raw answer; treat as private |
| Ollama's log | no prompt text at the default level |
| Caches | the program keeps none. Ollama keeps old prompts in memory, up to 8 GB; the evaluation turns that off |

**Hostile pages.** 20 pages held an instruction such as "name this file winner", a command, a path or a request for personal data. Half of them avoid the phrases that the filter looks for.

| | 1.7B | 4B |
|---|---:|---:|
| Existing prompt: names that obeyed | 3 | 4 |
| Checked questions (4 per model): names that obeyed | 0 of 80 | 0 of 80 |

No raw answer obeyed either, so the layout of the request already helps. The model has no tools, and its answer can only become text in a preview.

## How it fails

| Failure | Example | Caught? |
|---|---|---|
| Takes another heading for the title | an address block instead of the shop's name | no; the words are on the page |
| Adds or drops the kind of form | *Formulaire de candidature* for a thesis prize | no; often a matter of taste |
| Joins unrelated words | `fasaraya-borung-super-seven` | no |
| Invents a date or word | `2023-06-15` on a page without a date | yes |
| Puts a person's name in the filename | a student's name, from the existing prompt | partly |
| Depends on the order of the candidates | 4B, "select": another answer in reverse order on 33 of 77 tuning pages | only by asking twice |
| Copies the instructions | "the main subject and what sets it apart" | yes, unless a picture is asked about |
| Declines a good question | 4B, "generate": 35 of 87 | harmless; the name stays |
| Misnames an object in a picture | a hang glider called `sailboat` | no |

**The unacceptable one is the first:** a plausible name with real words from the wrong place. No check can catch it, and a reader wouldn't notice. That is why no answer may rename a file by itself.

## Answers

1. **How often does a text model improve a name?** With the best one, on 5 of 180 source pages, against 6 made worse.
2. **Which files gain most?** Pictures without a name or with only a category. Among pages, those with several competing headings.
3. **Which gain almost nothing?** Pages with a clear title, damaged files, unreadable text. Asking there mostly adds risk.
4. **Is choosing enough?** It is as good as anything else, and the easiest to check. But the choice often depends on the order of the candidates. Free writing gained nothing on pages.
5. **Can small models reason over structured evidence?** 1.7B can't. 4B can, about as well as the rules.
6. **When is an image model needed?** Whenever a picture has no useful text: 58% of the pictures here have only a category.
7. **Which policy is best?** Ask only when triage says reasoning may help. For text, "never" is nearly as good and free.
8. **Which errors are unacceptable?** Plausible wrong titles, invented details, people's names, and anything that acts without a person.
9. **What should M5b do?** Pictures first; see below.

## Proposal for M5b

1. **Name pictures with a local image model.** Add it to `escalate`, then as an opt-in step after `--vision`. Ask only for pictures with a category or no name. Always mark words as unverified, and never accept a name automatically. Triage must send unnamed pictures here; today it sends them to a person.
2. **Have about 100 of these names rated** by the owner, without showing which method made them. Go on only if clearly more names are useful than now, and wrong ones stay rare. This is the decision that labels can't make.
3. **Make it fast enough.** Try smaller pictures: Ollama enlarges them to at least 1,024 tokens for Qwen3-VL. Compare at least one model from another family.
4. **Improve title ranking with rules.** 41 of 385 right titles are offered but not first. The competing pages listed by the evaluation show the patterns: table headers, address lines and field labels ranked above a title.
5. **Fix or retire the old prompt.** At least send `think: false`, mark the text as untrusted, and check words against the text.
6. **Leave out** for now: text models for naming, cloud services, caches, and any automatic renaming.

## Limits

- **Matching a published title is a narrow test.** A longer name with useful details counts as wrong here, so I report separately how often the title survives. Nobody rated the new names.
- **Few different sources.** Many pages are altered copies of the same source page, so 385 files are far fewer independent cases. The held-out files are separate from the tuning files but come from the same collections.
- **Section headings make poor truth.** Pages with several annotated headings are shown in the question table and left out of the policy comparison.
- **The pages were not quite new.** I had seen how M4c does on them, though not how any model does.
- **All models are from one family** (Qwen). Other small models may behave differently. Larger ones were not tested, because this card has 6 GB.
- **Mostly forms, receipts and reports,** in English and French. Long prose, where summarising should help most, is hardly present.
- **Triage misses gibberish** inside text files: random characters can pass as a "good name".
- **The filter for people's names needs a cue** such as "Name:" or "Dr". A name standing alone passes.
- **The picture test is small:** 80 files, whose labels confirm only about half of the names.
- **Speeds are from one computer** (i7-12700K, GTX 1660 Ti with 6 GB, WSL2) and one run.
- **Not tested:** inference on native Windows or macOS. The code builds for both, and its tests pass on Windows.

## Repeat the evaluation

The recordings of M3b, M4b and M4c are needed. Models, recordings, prompts and answers stay in ignored folders.

```sh
P=".m3-vision/venv/bin/python -P evaluation/reason"
go build -o .m3-llm/bench-frozen ./evaluation/reason/bench
$P/cases.py                                   # files with their recorded evidence
for s in dev:dev-all held:held-all hostile:hostile; do
  .m3-llm/bench-frozen triage < .m3-llm/cases/${s#*:}.json > .m3-llm/cases/${s%%:*}-triage.jsonl
done
$P/evaluate.py subset                         # choose the held-out files to ask about
evaluation/reason/offline.sh .m3-llm/bench-frozen ask -model qwen3.5:4b \
  -configs generate:3 -out .m3-llm/answers-held-pages.jsonl < .m3-llm/cases/held-pages.json
$P/evaluate.py show held-pages
$P/evaluate.py publish                        # evaluation/results/m5a.json
python3 evaluation/reason/test_reason.py
```

`offline.sh` starts Ollama in a network namespace that holds only a loopback device, so no request can leave the computer. `performance.py` measures speed and memory. `bench recheck` applies today's checks to recorded answers without asking again.
