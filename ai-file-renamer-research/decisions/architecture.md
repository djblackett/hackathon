# Proposed architecture

Deliverable 5. **These are proposals.** The evidence is in `findings/`.

## In one paragraph

Keep the Go app and its extractor design. Make each file fail alone. Replace "take the best snippet and trust its label" with "gather candidate names, rank them, estimate whether the best one is right". Add a cheap test that says **what is missing**, and buy only that: better text, OCR, a group, or an LLM. Run two passes, so that the collection can inform each file.

## Pipeline

```text
Pass 1, per file, parallel and bounded
  0 fingerprint   size, SHA-256, cache lookup
  1 identify      signature -> container -> text checks
  2 extract       metadata, first pages, structure (time and memory limits)
  3 candidates    title lines, headings, fields, metadata titles

Between passes, once
  4 collection    exact and near duplicates, word and line frequency, image groups

Pass 2, per file
  5 rank          choose a candidate, estimate probabilities
  6 decide        accept | gather more | ask LLM | review | leave unidentified
       gather more = OCR, damage recovery or Tika, then back to 3
  7 name          template, date, uniqueness, script-safe characters
```

Your suggested order is close. Three changes:

- **Hashing comes first**, because a duplicate should cost nothing.
- **Collection analysis sits before naming.** Its word and line counts feed the ranker.
- **OCR and damage recovery are ways to get text**, not a later tier of cleverness. After either, the file returns to candidate ranking.

## Paths differ by kind

| Kind | Path | LLM can help? |
|---|---|---|
| Text-bearing document | 1, 2, 3, 5 | If no candidate is good |
| PDF without text | Render page 1, OCR, then as above | Same |
| Image with text | OCR, then as above | Rarely |
| Image without text | EXIF date, similarity group | Only a vision model, never a text one |
| Audio, video | Signature, tags, duration, date | Only after transcription |
| Data, logs, source | Schema or conventional name | Seldom worth it |
| Damaged | Recovery path, see `recovery-strategy.md` | If enough text returns |

## The rule that saves the most

**Never escalate without new evidence.** Before any LLM call, require at least 8 distinct content words that are not just format, size or path. Today 163 of 477 LLM-bound files in the two slices are images that would fail this check. A model given `png image 8x8` can only invent.

## Choosing the next step

Start with a table, not a learned policy:

| Missing | Cheapest fix | Cost seen here |
|---|---|---|
| Text, and the file is a PDF or image | OCR page 1 | about 0.4 s per image |
| Text, and the container is broken | Stream or local-header scan | milliseconds |
| Type | Magika, if the header is gone | 4 ms |
| A good candidate, though text exists | Group evidence, then LLM | |
| Nothing left to try | Stop | |

Score each option as `chance it changes the decision × value − cost`, and stop when none is positive. Take the chances from logs. The value-of-information idea is standard; the first estimates will be rough.

## Budgets

| Limit | Suggested default |
|---|---|
| Per file, local analysis | 5 s of processing, 256 MB |
| Pages read | First 3, plus the last for scans |
| Text kept | 20,000 characters |
| Expanded archive data | 200 MB, 10,000 entries, ratio 100 to 1 |
| LLM | A total per run, shown before it starts |

## Concurrency

- Extraction workers equal to CPU cores. OCR workers at half that, one thread each. LLM requests at 1 or 2 locally, 4 to 8 in the cloud.
- Stages joined by bounded channels, so that memory does not grow with folder size.
- Keep an OCR or model worker running. Starting a process costs 1.5 to 50 ms, a model about 0.5 s.
- A GPU, where present, should be used by one worker, loading one model at a time: all OCR, then all embeddings, then the LLM. Batching matters more than parallel requests.

## Cache

- Key: SHA-256, extractor name and version, settings hash.
- Value: extracted evidence, never only the final name, so that ranking can change without reading files again.
- Stored locally in one SQLite file with owner-only permissions, `--no-cache` and a command to clear it. It holds document text, so it is as sensitive as the files.
- Never cache failures caused by a timeout as permanent.

## Collection pass

| Signal | Use |
|---|---|
| Identical hash | Name once; list the copies |
| Near-duplicate text | Same base name plus a version mark: date, or `-v2` |
| Line seen in many files | Treat as boilerplate |
| Same template | Name by the parts that differ |
| Similar images | One group name with numbers |
| Shared organisation or project | A weak hint only |

**Safeguards against spreading a mistake:**

1. Group evidence can raise a file's own candidate. It never supplies a name by itself.
2. A hint travels one step, from files that a person confirmed or that score above 0.9.
3. At least two independent signals must link two files.
4. The report names the source: "from similarity to X".
5. Correcting one name withdraws every hint that came from it.

Whether propagation helps at all is unproven (open question 5). Duplicates and boilerplate are safe now.

## Shape in Go

```go
type Candidate struct {
    Text     string
    Source   string  // "pdf-font-title", "email-subject"
    Origin   string  // independence group: "embedded", "body", "ocr", "group", "llm"
    Page, Line int
    Features [17]float32
}

type Assessment struct {
    PType, PSubject, PName float64 // see confidence-and-escalation.md
    Missing []Need                 // NeedText, NeedOCR, NeedType, NeedTitle
    Conflicts []string
}

type Step interface {
    Name() string
    Applies(FileState, Policy) bool // Policy carries the privacy profile
    Cost(FileState) Cost
    Run(context.Context, FileState) (Evidence, error) // an error never leaves the file
}
```

`ExtractedFileInfo` and `TextSample` stay. A `TextSample` becomes the raw material for candidates, and the fixed weights in `sourceWeight` become one feature.

## What not to do

- No rewrite, no plug-in framework, no agent that plans its own steps.
- No embedding database.
- No model inside the main binary.
