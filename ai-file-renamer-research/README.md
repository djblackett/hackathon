# Local-first file intelligence for AI File Renamer

Research package, 26 December 2026. Repository examined: `djblackett/hackathon` at `17805d8`, unmodified.

## Start here

1. `executive-summary.md`, three minutes.
2. `decisions/roadmap.md`, if you are about to build.
3. `findings/repository-assessment.md`, for file and line references.

**Findings and decisions are separate.** `findings/` holds what was observed or read. `decisions/` holds proposals you can reject.

## Which file answers which deliverable

| # | Deliverable | File |
|---:|---|---|
| 1 | Executive summary | `executive-summary.md` |
| 2 | Repository assessment | `findings/repository-assessment.md` |
| 3 | Taxonomy of techniques | `findings/technique-taxonomy.md` |
| 4 | Libraries and models | `findings/libraries-and-models.md` |
| 5 | Architecture | `decisions/architecture.md` |
| 6 | Confidence and escalation | `decisions/confidence-and-escalation.md` |
| 7 | Recovery strategy | `decisions/recovery-strategy.md` |
| 8 | Evaluation | `decisions/evaluation.md` |
| 9 | Go and Rust experiment | `decisions/go-rust-experiment.md` |
| 10 | Roadmap | `decisions/roadmap.md` |
| 11 | Unproven directions | `findings/open-questions.md` |
| 12 | Bibliography | `findings/bibliography.md` |

The eight points for each recommendation are in `decisions/recommendations.md`, where low-hanging fruit is marked.

## Which file answers which research area

| Area | File |
|---|---|
| 1 Classical language methods | `findings/technique-taxonomy.md` |
| 2 Document types | `findings/document-types.md` |
| 3 Recovery | `decisions/recovery-strategy.md` |
| 4 Images | `findings/technique-taxonomy.md`, `findings/measurements.md` |
| 5 Small models | `findings/technique-taxonomy.md`, `findings/libraries-and-models.md` |
| 6 Evidence fusion | `decisions/confidence-and-escalation.md` |
| 7 Budgets, 8 Collections | `decisions/architecture.md` |
| 9 Privacy and security | `decisions/privacy-and-security.md` |
| 10 Go and Rust | `decisions/go-rust-experiment.md` |
| 11 Evaluation | `decisions/evaluation.md` |
| 12 Landscape | `findings/landscape.md` |

## For Codex and Claude Code

- Work one milestone at a time from `decisions/roadmap.md`. Its acceptance lists are the definition of done.
- Recheck line numbers against the current commit before editing.
- The repository's own `CLAUDE.md` wrongly says that there are no tests.
- Do not turn an item from `open-questions.md` into code without running its experiment.
- Do not describe a "plausible" or "claimed" point as established.

## Evidence

- `evidence/results/`: raw output.
- `evidence/labels-and-names.tsv`: 120 labelled files, with the app's and the ranker's names.
- `evidence/scripts/`: the scripts. `RUN.md` there gives the order. The corpus, govdocs1 slices 000 and 001, **may contain malware**, so use a container.

`findings/measurements.md` says what the numbers can and cannot support. The labels were written by an LLM; relabel them by hand before relying on small differences.
