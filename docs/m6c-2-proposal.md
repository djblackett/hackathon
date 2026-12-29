# M6c.2 · Proposal: versions and references

**Status: built and measured in [M6c.2](m6c-2.md), which is right where the two differ.** XMP history and tracked changes were left out, and no reading became `likely`. This is the earlier intent.

[M6c.1](m6c-1.md) says that two texts are probably versions of one document. M6c.2 would say which came later, when the files themselves show it, and which documents refer to one another.

**Recommendation:** build order first, and only from statements inside the files. Build references second, for ids that are written out. Leave names based on relations to M6d.

## Order of versions

The question is always asked of one pair that M6c.1 relates. Without `same-text`, *versions* or *a part*, no order is considered.

| Signal | Says | Can mislead |
|---|---|---|
| XMP history: an earlier state's id stored in the later file | this file came from that one | copied templates carry the history of the template |
| Incremental PDF: the earlier file is an exact beginning and ends completely | the longer file was saved later | almost nothing; forged on purpose |
| Tracked changes: the deleted text matches the other file | this file was edited from that text | changes accepted elsewhere |
| Stated revision, "Version 3", "Rev. B", in the same place of both | the order the author states | numbers of forms and standards; drafts that were never renumbered |
| Stated date in the same place of both | the same | dates of events, print dates, dates filled in automatically |
| Revision count and time of saving in Office files | how often and when it was saved | reset by export; the clock was wrong |
| File times, names such as `final2`, amount of text | **nothing** | a recovery sets new times, and longer isn't later |

| Reading | Needs |
|---|---|
| `later-version-of`, `likely` | an exact link: XMP history, incremental PDF or tracked changes, and nothing that contradicts it |
| `later-version-of`, `possible` | two separate signals that agree, such as a stated revision and a stated date |
| versions without order | one signal, or none |
| `insufficient` | signals that contradict each other |

- **An order is never passed along.** If A is before B and B before C, the pair A and C needs its own evidence.
- **A chain is shown as pairs.** Branches are possible, so there is no "newest version" and no "original".
- **A form filled in twice gets no order,** whatever its dates say.

## References

| Signal | Reading |
|---|---|
| the same stated number with the same label, such as *Invoice number*, in two documents that aren't versions | `mentions-same-id`, `possible` |
| one document names an id, and exactly one other states it as its own | `refers-to`, `likely` |
| a file name or link in the text that fits exactly one file | `refers-to`, `possible` |
| a picture whose recognised text is within one document | `picture-of-text`, `possible` |

**What doesn't count:** ids that more than five documents hold, account and customer numbers, telephone numbers, numbers under five characters, page and form numbers, and any title alone.

**Private values:** ids are kept as keyed hashes in the journal, like the values of M6c.1. A report says "the same invoice number", never the number.

## What has to be added

1. **Labelled values.** M6c.1 keeps a value with the two words before it. References need a small list of labels in English and French, and the difference between stating an id and mentioning one.
2. **History of a file.** `internal/parts` already reads XMP ids and Office properties. Tracked changes and incremental PDF saves are new.
3. **A new part of `internal/relate`**, still free of files, processes and network, with its own version.

No model, download, service or database is needed.

## How it could fail

| Failure | Guard |
|---|---|
| the later file is called the earlier | order only from the signals above; file times are never used |
| monthly invoices look like versions | differing values make it a form, as today, and a form has no order |
| one customer number ties everything together | ids held by more than five documents are ignored |
| a new document made from an old one inherits its history | the texts must be versions too |
| wrong recognition changes a digit | recognised ids are `possible` at most |
| forged history | the report names the signal, so it can be checked |

## How it would be judged

| Set | Contents |
|---|---|
| Known order | documents saved in steps by several programs; five releases of npm's documentation; the history of public Markdown files |
| Must have no order | forms filled in twice, translations, two branches of one draft, copies with new file times |
| Known references | letters that name invoices, reports with attachments |
| Must not be linked | shared customer numbers, form numbers, equal titles |

- **Everything made from one source stays in one half.** Rules are fixed before the held-out half is run, and it must be a **new** one, because the present half has been seen.
- **`likely` needs** at least 300 independent held-out pairs with at most 1 % wrong, and the upper bound is reported. Otherwise it stays `possible`.
- **A reversed order counts as wrong.** Saying nothing is counted apart and never as a success.
- **Speed:** 100,000 signatures in under 10 s, including one id that every document holds.

## In which order

1. Incremental PDFs and XMP history: exact, and the files are already read.
2. Stated revisions and dates.
3. Tracked changes.
4. Ids and references.

After each step the numbers decide whether the next is worth it.

## Not part of it

Names taken from related files (M6d), pictures that look alike (M6c.3), groups of whole projects (M6e), and any change to a file.

## To decide

**May the journal keep keyed hashes of labelled ids, such as invoice numbers?** Whoever has the journal could test a guessed number, and short numbers are easy to guess. I'd allow it, because M6c.1 already keeps such values and the journal is private, and leave out account and personal numbers altogether.
