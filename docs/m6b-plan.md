# M6b · Plan: damaged and similar files

**Plan only. Nothing here is built.** [M6a](m6a.md) relates files with equal bytes. M6b would find copies that are *almost* equal: cut off, damaged, re-saved or resized. None of these can ever be `proven`.

**Recommendation:** build steps 1 and 2 first. They rest on equal bytes, so they are nearly as safe as M6a and help most after a recovery.

| Step | Finds | Evidence | Strength at most |
|---|---|---|---|
| 1. Cut-off copies | a file that is the beginning of another | the whole shorter file equals the start of the longer one, checked by reading both | `likely` |
| 2. Damaged copies | copies with a hole or overwritten part | equal blocks of 64 KB at the same places | `likely` |
| 3. Pictures saved again | other size, quality or format | both picture hashes, then a comparison of the reduced pictures | `likely` |
| 4. Nearly equal texts | the same text in another format or with small edits | a small signature of the words, then the share of common passages | `possible` |

## What has to be stored

| Signature | Size per file | Where | Exists |
|---|---:|---|---|
| hash of the first 64 KB | 32 bytes | journal | no |
| hashes of 64 KB blocks, at most 256, spread over large files | up to 8 KB | journal | no |
| `phash`, `dhash`, size, `damage` | about 50 bytes | `analyze` report | yes |
| signature of the words, 64 numbers sealed with the journal key | 512 bytes | journal only | no |

Only files that aren't exact copies need them. The first 64 KB also select which files get block hashes, so most files never need those.

## How

- **Reading:** one more optional result of `internal/parts`, in the same process and with the same limits. `relate --similar` would switch it on. Without that flag nothing changes.
- **Matching:** hash maps again. A block that occurs in more than 50 files, such as zeros or a common header, selects nothing. Picture hashes are split into bands, and at most 50 candidates per file are compared. When that limit cuts something off, the report says so.
- **No chains.** If A resembles B and B resembles C, A and C aren't thereby related. Every group has one centre, and each member has to match it.
- **Direction only for damage.** "Is a damaged copy of" needs damage on one side. A smaller picture isn't automatically the derived one.

## Files to measure with

Everything can be generated, so nobody has to label anything:

- cut at 10, 50 and 90 %; a hole of 4 KB to 1 MB; 1 to 100 changed bytes
- pictures at three qualities and sizes, rotated, cropped, and as PNG
- the same text as DOCX, PDF and TXT, with 1, 5 and 20 % of the words changed
- **what must not match:** pictures from one series, screenshots of one program, forms with other entries, invoices from one sender, files with only the header in common

Thresholds are chosen on one half and reported on the other.

## Done when

- at most 1 in 100 reported pairs is wrong, for each step separately; a step that misses this isn't shipped
- the relations of M6a are unchanged, and nothing similar is called `proven`
- 100,000 signatures take less than 10 s, also when one block occurs everywhere
- without the flag, reports are the same byte for byte

## What later steps still need

| Step | Missing evidence |
|---|---|
| **M6c** Versions and references | stored revision and dates in one place; ids from PDF; stated numbers such as invoice numbers, sealed like ids today |
| **M6d** Names from relations | relations of M6a and M6b in the input of `naming.Fuse`, as a separate and weaker source |
| **M6e** Collections | all of the above, measured; folders as evidence, never as proof |

None of this is stored today. It should be added with the step that uses it.

## Decision for the owner

**May the journal keep signatures of text?** You allowed this for private journals. The signature in step 4 would show whoever holds the journal that two files share much text. If that is too much, steps 1 to 3 work without it.
