# M6e · Collections to review

**`collections` shows which recovered files belong together, keeps what you decide, and writes a plan with a place for every file.** Nothing is moved, copied, renamed or deleted, and nothing applies the plan.

| Held-out result, 979 files from 27 projects | |
|---|---:|
| Collections found | 415 |
| with a member that doesn't belong, by the strictest count | **16** |
| that join files of unrelated projects | **4** |
| Copies that need no look of their own | 177 |
| Files in the plan, each exactly once | 979 |
| Places used twice, source files changed | 0, 0 |

**It doesn't rebuild projects.** An experiment reached a quarter of a project on average, so that is left to you: `collections merge` puts collections together.

**Time saved for people wasn't measured.** The numbers below count entries to look at. Nobody was watched using it.

## From a folder to a reviewed plan

This run is real. The files are 15 from the held-out half, and paths and some output are shortened.

```
$ recovername collections scan --transactions recovered
15 files with 14 different contents, 6 collections
  transaction           1  they name each other's order, invoice or delivery number, and a common organisation
  versions              3  each has much of its text in common with the first one
  damaged               1  each seems to be a damaged, cut-off or partial copy of one file
  equal-files           1  all have the same bytes
  5 have a title; the others go by their id
  2 files are in no collection, 3 in several, 0 fit several others and joined none

$ recovername collections show versions-6
versions-61371cd32dd3  "cross-linguistic-influence-in-the-sound-system"  2 files  [possible, open]  ! nothing says which came first
why: each has much of its text in common with the first one
but: copies of one form with few differing values can look like versions
name: the title that 2 of 2 independent members with a title state
open first: "/home/me/recovered/f1bf2a20.pdf"
  1 "/home/me/recovered/f1bf2a20.pdf"  proposed: "cross-linguistic-influence-in-the-sound-system.pdf"
  2 "/home/me/recovered/ffeead42.pdf"  proposed: "cross-linguistic-influence-in-the-sound-system.pdf"
      also in 1 other collections
order: not stated

$ recovername collections accept versions-6
$ recovername collections rename --name isb15-poster versions-6
$ recovername collections leave versions-8d
$ recovername collections plan
    2  documents/adding-new-builtin-languages-for-syntax-highlighting/
    2  documents/isb15-poster/
    1  review/duplicates/
    1  review/possible-damaged-copies/
    4  transactions/transaction-8c33df3c61a1/
    2  unsorted/data/
    3  unsorted/documents/
15 files: 15 with a place, 0 for you to choose, 0 stay where they are

$ recovername collections check
the plan is valid: 15 files, each with one place or left where it is. Nothing was applied
```

`recovername` stands for `go run ./cmd/recovername`. `go run ./cmd/client collections …` is the same command.

| Command | Does |
|---|---|
| `scan FOLDER` | runs `analyze`, `relate` and `combine`, then groups the files. Everything goes to one private folder, `recovery-review` or `--dir` |
| `build` | groups files from reports that you have already: `--from`, `--relations`, `--combined` |
| `list` | collections, filtered by `--kind`, `--strength`, `--state` or `--doubtful`. Also `--unassigned`, `--undecided` and `--common` |
| `show ID` | members, names, evidence, contradictions and the order of versions |
| `review` | goes through open collections and asks about each |
| `accept`, `reject`, `leave`, `reviewed` | your decision |
| `rename`, `remove`, `split`, `prefer`, `merge`, `reset` | your changes |
| `plan` | writes `plan.json`. `--accepted-only` ignores what you didn't accept |
| `check` | tests `plan.json` after you edited it. `--output` also looks for places that are taken already |

An ID can be shortened. Options come before it. The exit status is 0, 1 for an error, and 3 for a valid result that is incomplete or needs a choice.

**An interrupted scan goes on where it stopped,** because results are kept in a journal. A scan takes the options of `analyze`, such as `--ocr` or `--vision`. They stay off unless you ask.

## What makes a collection

**Each kind rests on one kind of relation, and nothing leads from one kind to another.**

| Kind | Who belongs | Strength at most |
|---|---|---|
| `equal-files` | the same bytes | proven |
| `equal-pictures` | every pixel equal at full size | proven |
| `equal-text` | the same words in the same order | proven |
| `versions` | documents compared with the first of a family | possible |
| `renditions` | parts, extracted pages, other formats, previews and pictures of one document | possible |
| `damaged` | cut-off, damaged and partial copies of one file | possible |
| `damaged-siblings` | damaged files whose common source isn't here | possible |
| `pictures` | one picture saved again, resized or cropped | possible |
| `embedded` | files that one file holds byte for byte | proven |
| `references` | documents that name the number of one document | possible |
| `stated-project` | documents that state one project number and one organisation | possible |
| `transaction`, with `--transactions` | trade papers that name each other's numbers and one organisation | possible |
| `manual` | what you merged | that of its weakest part |

- **Members were compared with the centre, not with each other.** If B is part of A, and C is part of B, there are two collections. C isn't said to be part of A.
- **There is no score.** A collection is as strong as its weakest member. Being in one is no evidence for anything, so nothing becomes `likely` here.
- **A file can be in several.** If it fits two of one kind, it is marked undecided in both. If it fits several files equally well, it joins none and `list --undecided` shows it.
- **IDs stay the same** when files move or members join, because they follow from the kind and the content of the centre.
- **Copies are listed once.** A group of 50,000 equal files is one list, not pairs.

### What connects nothing

`list --common` shows these apart:

- forms filled in more than once, and common passages
- licences, codes of conduct and copyright notices
- a file held by more than 5 unrelated documents, such as a logo
- a document that more than 20 others refer to
- stored parts such as fonts and small images
- a number that two documents share without showing whose it is
- numbers in tables. Two lists of bug reports share dozens of them, row by row

### Transactions

A paper joins the order that its references lead to, in at most two steps: a receipt names the invoice, and the invoice names the order. **Each step needs the number and an organisation that both name.** A statement of account that names papers of two orders joins neither. A paper whose own reference can't be followed is never taken for the start.

### Names of collections

- **From titles in the text of the members.** File names, borrowed names, picture labels, folders and stored titles never count.
- **Two independent members must state it,** and more than any other title. Copies count once. Kinds that describe one document take that document's title, and `show` says that it has one source.
- **No number, person or organisation,** and no title of a CV, invoice or similar, unless you add `--identifying`. Files with withheld details give no title.
- **Otherwise the ID is the name.** The same happens when collections about different documents would get one title.

The rules for people and organisations are lists of patterns. They can miss a name, so look at names before you share a plan.

## Decisions

- **They are kept apart,** in `decisions.json`. What was found stays unchanged, and `reset` brings it back.
- **They stop counting** when a member, a copy, a strength or a contradiction behind them changes. `list` says so, and the collection is open again.
- **Accepting approves the grouping only.** It allows no deletion, no change and no name for other files.
- **`merge` is only for people.** No rule joins two kinds.

## The plan

`plan.json` has one entry for every file: source, SHA-256, folder, filename, collection, reason, and whether you accepted the collection behind it. You may change `action`, `folder` and `filename`.

| `action` | Meaning |
|---|---|
| `place` | goes to this folder under this filename |
| `choose` | several folders fit equally well. You decide |
| `keep` | stays where it is |

- **Folders are shallow:** a kind of content and a name, such as `documents/isb15-poster`. This is a new order, not the old one.
- **Copies and damaged files have folders of their own** and are never left out.
- **`check` refuses** absolute paths, `..`, reserved and invisible names, more than 4 levels or 200 bytes, two files for one place, folders that differ only in case, files that weren't analysed, changed files, missing files and misspelt fields.
- **It uses the checks of [M0](m0.md)** for names, links and existing files, so a later step can publish verified copies the same way. That step doesn't exist yet.

Reports, decisions and plans hold paths and titles. They are private files, and `/recovery-review/` is ignored by Git.

## Measured

**The corpus is new.** It has 24 research packages from Zenodo and 14 open source projects at three releases each. Each project belongs to one half with all that was made from it. File names, folders and times were removed. Some files were copied, cut off, converted, resized or cropped. The trade papers are made up, because real ones are private.

**The rules were committed first** (`6aaf103`), then the held-out half was built and measured once. A collection is wrong if one member is. "At most" is the upper end of the 95 % interval.

### Held out, by kind

| Kind | Collections | Wrong | At most | Members missing |
|---|---:|---:|---:|---:|
| equal files | 132 | 0 | 2 % | |
| transactions, made-up papers | 81 | 0 | 4 % | 27 of 243 |
| versions | 74 | **8** | 19 % | **107 of 238** |
| renditions | 44 | **5** | 22 % | |
| damaged | 24 | 0 | 12 % | 0 of 24 |
| pictures | 19 | **2** | 30 % | 21 of 54 |
| references | 18 | 0 | 15 % | |
| equal text | 18 | 1 | 24 % | |
| embedded | 5 | 0 | 45 % | |

`damaged-siblings`, `equal-pictures` and `stated-project` didn't occur, so they are tested only on made-up reports.

**What the 16 wrong ones are:**

| | Collections |
|---|---:|
| a licence or code of conduct of several projects | 4 |
| delivery notes of 8 orders on one form, read as versions | 1 |
| one document or picture under two paths, such as `CHANGELOG` and `docs/CHANGELOG` | 7 |
| similar scripts or guides of one project | 3 |
| three charts with the same labels, so the words are equal | 1 |

- **Truth is the original path.** The last three rows, 11 collections, are related files that this count calls wrong.
- **10 of the 16 carried a mark** for a closer look: a contradiction, an undecided member or no known order. The other 6 look like any other uncertain collection.
- **The licences were fixed afterwards.** Their recorded name was a line from the middle of the text, which the rule didn't know. The same files now give 12 wrong collections, and none joins unrelated projects. **That is no independent test,** because the fix was made after seeing them.
- **Versions are often missed.** 45 of the 107 missing members are in another kind of collection instead, and licences no longer count as versions on purpose. Many of the others changed too much between releases that are years apart.
- **Some documents are split:** 9 have several collections of versions, and 12 have several of renditions.

### Against other ways

| Held out | Entries to look at | Files of unrelated projects together |
|---|---:|---:|
| 1. each file alone | 979 files | |
| 2. the report of `relate` | 877 entries, besides the files | 48 relations, 8 groups |
| 3. collections | 415, and 192 files in none | 4 |
| 4. with ambiguity | the same, 19 files left open | the same |
| 5. with transactions | included above, 81 | 0 |

**62 decisions for 100 files,** or 46 without proven groups. These are counts of entries, not of time.

### Names

73 of the collections have a title. For 43 it is the first heading of the document. For 16 it is another heading, such as `bug-fixes`, which is true but says little. The other 14 are PDFs and weren't checked.

### Projects

| Held out | Groups | Mix projects | Largest | Of a project, on average |
|---|---:|---:|---:|---:|
| join all collections with a common file | 193 | 4 | 9 files | 24 % |
| join all relations | 179 | 3 | **58 files** | 33 % |
| join only where two kinds agree | 0 | | | 0 % |

**So there are no automatic projects.** The files of a project mostly don't mention each other. Joining more relations puts strangers together long before it completes a project.

### Time and memory

The held-out scan took 24 s and 341 MB. Grouping took 0.05 s of that.

| Made-up reports | Group | Open again | Plan | Memory at most | Report | Plan file |
|---|---:|---:|---:|---:|---:|---:|
| 1,000 files, 450 collections | 0.06 s | 0.02 s | 0.04 s | 27 MB | 0.6 MB | 0.6 MB |
| 10,000 files, 4,500 | 0.3 s | 0.05 s | 0.2 s | 83 MB | 5.9 MB | 6.2 MB |
| 100,000 files, 45,000 | 2.8 s | 0.4 s | 1.6 s | 560 MB | 59 MB | 62 MB |
| 100,000 files, one family | 2.8 s | 0.3 s | 1.4 s | 420 MB | 32 MB | 50 MB |
| 100,000 equal files | 1.0 s | 0.3 s | 1.5 s | 476 MB | 32 MB | 59 MB |

- The largest one has 120,000 memberships. One decision takes about 0.3 KB.
- **Memory is that of the whole process.** `--memory` of `relate` limits only its index. Grouping has no limit of its own and needs about 6 KB for each file.
- **Solved in [M8a](m8a.md): the large reports of [M6d](m6d.md) in `combine`.** Before that, 50,000 equal files with different names gave 145 MB and needed 1.1 GB. `collections` reads that report piece by piece, with 235 MB, and writes 19 MB.
- **A scan doesn't get there with equal files.** It analyses one of each, so all have the same name. 50,000 real copies took 30 s and 480 to 630 MB.

### Checked by tests

- **Contamination:** a logo, a form, a passage, a licence, a much cited law and two lists of numbers join nothing.
- **Names:** one misleading member, a tie, copies, stored titles, headings, people and firms.
- **Decisions:** every change behind a decision makes it stop counting, and a change elsewhere doesn't.
- **Plans:** 29 ways to spoil one are refused. Random file names never led to an invalid plan.
- **The workflow** on real files, with unchanged sources and private reports.
- **No access:** `internal/collect` can't open files, start programs or use the network.
- **Nothing else changed:** `analyze`, `relate`, `combine`, `suggest`, `images` and `scan` give the same results as before, apart from times.
- **Windows:** the new tests pass there natively. macOS wasn't tested.

## Known gaps

| Gap | Effect here |
|---|---|
| Forms with few differing values look like versions | papers of different orders can share a collection, unless each is in a transaction |
| Titles are sometimes a later heading | the folder has a poor name until you change it |
| A cut-off PDF often has no name | its collection helps only if the whole file is here. See [M7](m7-proposal.md) |
| Some text files are taken for YAML by the older analysis | the suggested extension is `.yaml` |
| Transactions were tested on made-up papers only | they stay off unless you ask |
| No previews | `show` prints paths. Opening a recovered file in another program is up to you |
| Names of people and firms are found by patterns | an unusual one can get into a folder name |

**Investigated and left out:** automatic projects, for the reason above. Previews: small pictures would have to be kept in files, which M6c.3 rules out for privacy. Compact JSON for the other reports: it saved 18 % on disk and nothing in memory.

**Not tested:** real recovered disks, real business papers, other languages in any number, and whether people find this quicker.

## Sources

[Results](../evaluation/results/m6e.json). Repeat with `python3 -P evaluation/collections/corpus.py fetch`, then `build dev`, then `measure.py groups dev` or `measure.py scale` and a built program.

The Zenodo records are 495474 (CC BY-SA 4.0), 4994252 and 25072543 (CC0), and, all CC BY 4.0: 3240296, 3354194, 3572061, 5554826, 6413010, 7353641, 10947437, 10949378, 14175792, 15598355, 17855310, 18328494, 19335256, 20021867, 20790009, 21202190, 21202261, 24053081, 24460312, 24733304 and 25613605. The projects and releases are listed in `corpus.py`; each keeps its own licence. No downloaded file is in this repository.
