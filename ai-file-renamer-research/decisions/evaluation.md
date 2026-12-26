# Evaluation and benchmarking

Deliverable 8. A proposal. The pilot in `evidence/` already implements a small version.

## The headline number

**Good names at a fixed error rate**: of all files, the share given a good name automatically while at most 10% of accepted names are bad. It falls if the system guesses, and falls if it gives up. LLM calls are reported beside it, never alone.

## Corpus

About 1,500 files, in three parts. Keep the test part unopened until a release.

| Slice | Files | Source | Terms |
|---|---:|---|---|
| Mixed real documents | 500 | govdocs1, other slices than 000 and 001 | Publisher: free for research and, to the best of its knowledge, redistributable |
| Modern formats | 200 | NapierOne, 44 types | Open access including commercial use, with acknowledgement |
| PDFs with a natural name | 200 | CC-MAIN-2021-31-PDF-UNTRUNCATED, which keeps original URLs | Common Crawl terms; do not redistribute, publish hashes |
| Business documents | 100 | SROIE, CORD or FUNSD; read each licence first | **Terms not verified here** |
| Images: photos, screenshots, charts, posters, scores, receipts | 250 | Your own, plus openly licensed ones | Record each licence |
| Multilingual, at least 8 languages and 4 scripts | 100 | Government and Wikipedia-derived documents | Record each licence |
| Unidentifiable: noise, blank scans, numeric data | 50 | Made or chosen | |
| **Your own recovered files** | 100 | Kept private, never committed | The slice that matters most |

Avoid RVL-CDIP as a yardstick: 8.1% label errors and at least 32% train and test overlap.

Within each slice, include tidy documents with headings and untidy ones without, and files both rich in metadata and stripped of it.

**Made versions of each file**, by script and seed: extension removed; wrong extension; random name; metadata stripped; stale metadata from another file; last 30% lost; first 4 KiB lost; 4 KiB hole; exact copy; edited copy; same template with other details.

## Labels

For each file: true type, required concepts, optional concepts, concepts that would mislead, document type, whether a good name is possible, and an example name. Format: `evidence/labels-and-names.tsv`.

- Two people label 300 files independently. Report agreement (Cohen's kappa). Under 0.6, fix the instructions first.
- **Relabel the pilot's 120 by hand.** An LLM wrote them.

## Metrics

| Need | Metric |
|---|---|
| Correct type | Accuracy and macro-F1, intact and per damage kind |
| Informative name | Required concepts present |
| Accurate name | Share of words that are relevant; count of misleading concepts |
| False confidence | Bad names among accepted; expected calibration error; bad names above 0.8 |
| Unnecessary escalation | LLM calls where the local best was already good, plus calls that could not help |
| Abstention quality | Area under the risk-coverage curve; correct refusals on unidentifiable files |
| Consistency | Same file with another random name gives the same result; same template gives the same pattern |
| Uniqueness | Share of files whose name needed a number |
| Privacy leakage | Bytes sent per file; planted markers (fake account numbers, GPS) found in outgoing text, names, logs |
| Robustness | Share of inputs in the report exactly once: must be 100% |
| Throughput | Files per second, median and 95th percentile per file |
| Memory | Peak, including workers |
| Cost | Processor seconds, GPU seconds, tokens and money per 1,000 files |

## Systems to compare

| | System |
|---|---|
| A | Current app, commit `17805d8`, `metadata-only` |
| B | Better deterministic analysis: PDF engine, legacy Office, ranker, calibrated confidence |
| C | B plus OCR and any other small model |
| D | Local LLM on every file, one 3 to 8 billion parameter model |
| E | Cloud LLM on every file, public documents only |
| F | C, with an LLM only when the policy asks |

Two controls make the result meaningful:

- **D and E get the same extracted text as B.** Otherwise you measure the PDF library.
- Add **B plus LLM choosing by number**, to separate choosing from writing.

Expected questions answered: is B close to D? Does F match E on far fewer calls?

## Human judgement

- Raters see the file and names from two systems, unlabelled and in random order, and pick: A, B, both good, neither.
- Then one question: "Would you find this file again by this name?"
- 200 pairs per comparison and three raters give a usable answer. Report intervals.

**Automated scores** run on every commit and catch regressions. **People** decide whether a release is better. **LLM judges**, if used, only sort cases for people to look at. Published work finds position, length and self-preference bias in LLM judges, although strong ones agree with people about 80% of the time. A 2026 study found that a filename alone can shift such a judge's score. Never let a model judge names from its own family.

## Statistics

- Pair the comparison by file (McNemar for good or bad; bootstrap for others).
- With 116 files, intervals are about 9 points either way. To detect 5 points, plan on roughly 800 or more.
- Report per type. A single average hides a 0% on spreadsheets.
- Fix seeds and record versions, hardware and model hashes.

## In CI

| When | What | Limit |
|---|---|---|
| Every push | 60 small files, all damage kinds | Under 60 s; no file missing from the report |
| Nightly | 500 files, systems A to C | Fails if bad accepted names rise by more than 2 points |
| Release | Full set and human pairs | |
