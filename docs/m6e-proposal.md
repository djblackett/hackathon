# M6e · Proposal: collections to review

**Status: built, with changes.** [M6e](m6e.md) describes what exists. This is the proposal as it was. It rests on what [M6d](m6d.md) and the relations of [M6a](m6a.md) to [M6c.3](m6c-3.md) measured.

M6e would show which recovered files seem to belong together, so that a person can review a family, a transaction or a project at once. It would suggest folders on paper. It would move, rename and merge nothing.

**Recommendation:** build one view over the existing relations, not a clustering algorithm. Start with families of versions and copies, because those are measured, and add transactions and projects only if they pass a test of their own.

## What a collection is

A collection is a list of files with one stated reason. Each kind has its own rule for who belongs:

| Kind | Who belongs | Rests on | Strength at most |
|---|---|---|---|
| Equal content | every file with the same bytes, pixels or words | `copies`, `pixels-N`, `text-N` | proven |
| Versions of a document | members of one family, compared with its first member | `versions-N` | possible |
| One picture and what was made from it | copies saved again, crops, damaged copies, each linked with the picture itself | `looks-N`, `shows-part-of` | possible |
| Damaged and intact | a damaged file and its only counterpart | `cut-off`, `damaged-copy`, `fragment` | possible |
| A document and its media | a picture stored inside a document that also exists as a file | `holds` from `relate --inspect` | proven for the bytes |
| A transaction | documents that state one order, invoice or case number and name the same firms | `refers-to`, `shared numbers` | possible |
| A project | several of the relations above, between files that a person already put in one collection | the others | possible, and never by itself |

**No kind is built from similar names, a common folder, a common form or a common subject.** M6c.1 and M6d showed that forms and passages connect unrelated documents.

## Rules

1. **No chain across kinds.** A picture inside a report and an invoice that quotes the report do not make one collection. Each kind keeps its own list.
2. **A file may be in several.** A logo belongs to every document that holds it. A file in more than 20 collections of one kind is shown once, as "common material", and joins none.
3. **Each member has its own reason and strength.** The collection has no score. The weakest link is shown first.
4. **Doubt is listed, not solved.** A file that fits two collections is shown in both, marked. A file with contradictory statements is listed beside the collection, not in it.
5. **Limits are counted.** Collections above a fixed size are cut, and the report says how many were left out.
6. **Nothing learns from a grouping.** Being in a collection is no evidence for a name or for another relation.

## Names of collections

- Taken from what **most members state themselves**, never from a borrowed name. M6d keeps the two apart, so this can be checked.
- At least two members with different content must state it. Otherwise the collection is named by its kind and number, such as `versions-3`.
- No number, person or organisation appears in a name of a collection, unless the user asks for it with an option.
- Two names with equal support are both shown.

## Review and export

```
collection   versions-3 · 4 files · possible
name         regional-population-report        stated by 3 of 4
members      report-revision-1.pdf    states revision 1
             report-revision-2.docx   states revision 2
             f0012.txt                no version stated            ← look here first
             f0044.pdf                fits this and versions-9     ← undecided
suggested    documents/regional-population-report/
```

- **A folder is a suggestion in the report.** It has at most two levels, a kind and a name.
- **The user decides per collection:** accept, take a file out, split, or leave. Decisions are kept in a separate file by content and path, so a later run does not ask again.
- **Export** writes a plan that a person can read and edit. Applying a plan stays a separate step with verified copies, as in [M0](m0.md), and is not part of M6e.

## Plan

| Step | Result | Done when |
|---|---|---|
| 1. View | `collections` reads the reports of `analyze`, `relate` and `combine` and lists kinds with a measured relation | same output for the same reports; 100,000 files in under 10 s and 1 GB |
| 2. Transactions | documents linked by number and firm | at most 1 in 100 members is wrong, by family, on held-out documents that were not used before |
| 3. Decisions | accept, split and leave, kept between runs | a changed file is noticed and asked again |
| 4. Projects | collections joined by a person, with proposals | shown to save time in a review by people; otherwise left out |
| 5. Export | an editable plan | a plan never names a file outside the reports |

## To measure

- **Wrong members** by family and by kind, not by pair. One wrong member can spoil a collection of 50.
- **Files in the wrong of two plausible collections.**
- **Work for the reviewer:** decisions needed per 100 files, against a list of single files.
- **Material that connects everything:** logos, licence texts, forms, standard letters.

## Open questions

- **Fresh test data.** The held-out halves of M6c have been seen. Transactions and projects need new ones, best from a real set of files that somebody has sorted before.
- **How large a collection stays readable.**
- **Whether projects can be found at all** without names and folders. If not, step 4 should only help a person to join collections.

## Not part of M6e

Automatic moves or renames, merging files, repairing damaged files, new models, any transmission of content, and any change of defaults.
