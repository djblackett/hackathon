# M6 · Proposal: how recovered files belong together

**Status:** M6a is built and described in [M6a](m6a.md). [M6b](m6b.md) covers cut-off and damaged copies, [M6c.1](m6c-1.md) similar texts, [M6c.2](m6c-2.md) versions and references, [M6c.3](m6c-3.md) pictures that look alike, and [M6d](m6d.md) names from related files. The next step would be M6e, collections to review, with its own [proposal](m6e-proposal.md).

M5c names each file by itself. M6 finds relations between files: copies, versions, damaged twins, sidecars and collections. It would report them and, later, use them to improve names.

**Recommendation:** start with M6a, the relations that can be proven from hashes and stored ids. They need no model, no database and no guessing.

[M5c](m5c.md) · [M4a](m4a.md)

## What each relation needs

| Relation | Evidence that decides it | In an M5c report | Missing |
|---|---|---|---|
| Exact duplicates | equal SHA-256 | `sha256`, `sameAs` | nothing |
| Near-duplicate pictures | perceptual hashes, size, format | `phash`, `dhash`, `similar` | nothing |
| Intact and damaged variants | near-duplicate, or equal beginning, with damage on one side | `damage`, `similar` | hash of the first 64 KB; hash of the decoded part of a picture |
| Embedded and separate copies | hash of a picture inside a document or archive equals a file | – | hashes of embedded parts |
| Document versions | same title or id, text mostly equal, different dates or revisions | name, title with `--evidence` | a small signature of the text; stored revision and dates in one place |
| Related documents | same reference, case or invoice number, or project name | with `--evidence` | a list of stated identifiers, with private ones hashed |
| Screenshot of a document or app | words in the screenshot also occur in the document | with `--evidence` | the signature of the recognised words |
| Sidecars (XMP, subtitles, thumbnails) | an id or original name stored inside, or an equal media duration | – | those ids, read from the sidecar |
| Project collections | several of the relations above, and the same folder | `path` | relations first |

M5c prepares three things for this:

- **Stable ids.** `id` depends on path and content, and `sha256` on content alone.
- **Origin.** Every name part says which channel it came from. `settings` holds the model, runtime and vocabulary behind each result, so that values from different models are never compared by accident.
- **A journal by content.** Results are kept under stage, settings and SHA-256, so M6 can add signatures without repeating recognition.

## Architecture

```
analysis report ─► signatures ─► candidates ─► checks per relation ─► relations report ─► preview of groups
   (M5c)            (one file)    (hash maps)    (pairs)                (typed, explained)
```

- **`internal/relate`** gets signatures and returns relations. It opens no file, starts no program and uses no network, like `internal/reason`. A test should enforce that.
- **Signatures** come from the pipeline in `internal/app`, as one more cheap step after a file is opened, inside the same disposable parsers. A signature is small and has a fixed size.
- **Candidates** come from ordinary hash maps: equal hashes, equal ids, equal bands of a signature. Comparing all pairs is never needed, and neither is a vector database.
- **A relation** holds two ids, a type, the evidence, a strength (`proven`, `likely`, `possible`) and, where it has one, a direction such as "is the damaged copy of".
- **Groups** are built per type. Only `proven` relations may chain. A likely relation joins a file to a group only if it fits the first member, the rule that picture groups follow today.

```json
{"schema": "relations-1", "from": "3ca987e1…", "to": "6f10708b…", "type": "damaged-copy-of",
 "strength": "likely", "why": ["the same first 64 KB", "the end is missing"]}
```

## Plan

| Step | Result | Done when |
|---|---|---|
| **M6a** Proven relations | exact copies, embedded copies, ids stored in sidecars; `relate` command that reads a report and prints groups | no false relation on the existing files; 100,000 made-up signatures in under 10 s |
| **M6b** Damaged and similar | equal beginnings, decoded parts, near-duplicate pictures and texts | measured on copies damaged on purpose; at most 1 in 100 reported pairs is wrong |
| **M6c** Versions and references | order of versions, shared stated identifiers, screenshots of documents | measured on generated version chains and unrelated files with similar titles |
| **M6d** Names from relations | a damaged copy can take the name of its intact twin; versions get equal names with a stated date | previews only; each borrowed name says which file it came from |
| **M6e** Collections | a review view of projects, never automatic folders | only if M6a to M6c prove reliable |

Each step can ship alone and changes no default.

## Rules to keep

- **Preview only.** Relations never move, merge, delete or rename a file. A duplicate is never removed for the user.
- **Private values stay inside.** Account and personal numbers are compared as keyed hashes and never printed. The filter for sensitive details knows only some patterns, so its silence proves nothing.
- **Borrowed names are marked.** A name from another file is a new channel in fusion, weaker than anything the file states itself.
- **Models stay out.** Picture labels and generated names may support a relation but never create one. Embeddings are still not stored.
- **Hostile files.** Stored ids can be forged, so an id alone is `likely`. Only equal content is `proven`. Embedded parts are counted and limited like archives are today.

## Decisions for the owner

**All three are decided:** text signatures only in private journals; archives one level deep, within limits; copies first.

1. **Is a text signature acceptable in saved reports?** It cannot be turned back into text, but it can show that two people hold the same document. I'd store it only in the journal.
2. **May M6 read inside archives?** Embedded copies need it. I'd reuse the present archive limits and go one level deep.
3. **Which matters first: cleaning up copies, or rebuilding projects?** The plan assumes copies.
