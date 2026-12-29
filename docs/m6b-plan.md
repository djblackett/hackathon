# M6b · Staged plan: damaged and similar files

**Stages 1 and 2 are built and measured in [M6b](m6b.md). Stage 4, texts, is built as [M6c.1](m6c-1.md), and stage 3, pictures, is planned as [M6c.3](m6c-3-plan.md).** Where the measurements lowered a strength, M6b is right and this plan is the earlier intent. [M6a](m6a.md) relates files with equal bytes. M6b finds files that are *almost* equal: cut off, damaged, re-saved or edited. Similarity suggests a pair; only a check of the pair establishes a relation.

**Recommendation:** M6b delivers stages 1 and 2. They rest on equal bytes and help most after a recovery. Stages 3 and 4 follow one at a time, each only if the one before meets its target.

| Stage | Finds | Switched on by | Ships |
|---|---|---|---|
| 1. Cut-off copies | a file that is the beginning of another | `relate --damaged` | first, alone |
| 2. Damaged copies and fragments | files that share most of their parts | `relate --damaged` | after stage 1 |
| 3. Pictures | re-saved, resized, rotated, then cropped | `relate --pictures` | later |
| 4. Texts | the same or overlapping words | `relate --text` | later, optional |

Without these flags, `relate` reads the same files and writes the same report as today. Nothing is ever renamed, moved, repaired or deleted.

## Two statements, never one

A relation states what was **compared** and, separately, how it is **read**. "All 40,960 bytes of A are the first bytes of B" is `proven`. "A is a cut-off copy of B" is a reading and is at most `likely`.

| Strength | Means |
|---|---|
| `proven` | bytes compared by the program. Never used for a reading |
| `likely` | the check passed, one counterpart fits, nothing speaks against it |
| `possible` | a resemblance with no decisive check, or something speaks against it |
| `insufficient` | several files fit equally well. Up to 5 are listed, none is chosen |

A pair below every threshold is not reported. A pair that was not compared because of a limit is counted, and the report is marked incomplete. No score is called a probability. No relation except equal content chains, and no file is called the original.

## What real files showed

6,568 different files, 2 GB, from the recordings of earlier milestones. They include files that we derived or damaged ourselves, so these numbers do not say how many pairs are unrelated.

| Two files share | Pairs | Of those |
|---|---:|---|
| the first 4 KB | 1,248 | 1,016 are not a beginning of each other |
| the first 64 KB | 154 | 59 are not |
| the first 256 KB | 51 | 27 are not |
| at least one 4 KB block, anywhere aligned | 1,342 | only 321 share half of the smaller file |

So an equal beginning selects a candidate and nothing more, and a few shared blocks mean little.

## Stage 1: cut-off copies

**Candidates:** a hash of the first 4 KB, and of the first 64 KB for larger files. **Check:** SHA-256 of the whole shorter file against the same length of the longer one. Each longer file is read once, noting the hash at every length asked for.

| Rule | Threshold |
|---|---|
| Shortest file considered | 4 KB |
| `prefix-of`, `proven` | every byte of the shorter equals the start of the longer |
| read as *cut off*, `likely` | one counterpart; the shorter's structure is broken; a JPEG, PNG or GIF reaches 4 KB past its header, another checked format is 64 KB or more |
| read as *cut off*, `possible` | unknown format or plain text, and at least 64 KB |
| no reading | the shorter is complete in itself |
| `insufficient` | two longer files fit that are not beginnings of each other |

- **Format's end:** JPEG end marker, PNG `IEND`, GIF trailer, ZIP directory, PDF `%%EOF`, and the stated size in RIFF and MP4. No decoding is needed.
- **Why a complete shorter file gets no reading:** an older PDF is the beginning of its incrementally saved successor, and a photo is the beginning of the same photo with a video appended.
- **Why 4 KB past the header:** pictures from one camera can share tens of KB of header.
- **Zeros at the end:** recovery tools pad files. If the shorter file differs only by 16 or more zeros at its end, the comparison stops before them, the relation is `padded-prefix-of`, and the reading stays `likely` at most.
- **Chains:** if B continues A and C continues B, both are stated, and A points to C.
- **Bounds:** at most 1,000 different lengths are checked against one beginning. More are counted as not compared.

## Stage 2: damaged copies and fragments

**Approaches for finding shared parts:**

| Approach | Finds | Misses | Choice |
|---|---|---|---|
| Fixed 64 KB blocks | holes and overwrites in place | anything shifted by one byte | no |
| Content-defined chunks, 8 KB on average | the same, plus inserted and deleted bytes, lost beginnings and fragments | damage spread through every chunk | **yes** |
| Rolling hash at every position | the most | nothing important, but costs much more memory and time | no |

A chunk is **distinctive** if it has more than 16 different byte values and occurs in at most 20 contents. Others, such as zeros or common headers, select nothing and count as not shared. **Coverage** is the matched distinctive bytes divided by all bytes of the smaller file.

| Reading | Needs |
|---|---|
| *fragment of*, `likely` | coverage ≥ 80 %, ≥ 64 KB, smaller file at most half the size, one counterpart |
| *damaged variant*, `likely` | coverage ≥ 50 %, ≥ 64 KB, matches in the same order, one counterpart, and damage on exactly one side |
| *shares segments*, `possible` | coverage ≥ 25 % and ≥ 32 KB, or a `likely` rule that failed on damage or counterpart |
| `insufficient` | the second-best counterpart is within 10 points of the best, and the two are not copies or beginnings of each other |
| not reported | anything less |

- **The fact reported** is the matched ranges, compared byte for byte, at most 16 per pair.
- **Damage** means a missing format end, a long run of zeros, or a structure that no longer reads. A file that opens can still be damaged.
- **Not found:** files under 64 KB, and changes inside compressed data, where one edit changes everything after it.

## Stage 3: pictures

The present hashes matched 65 of 51,040 unrelated pairs in [M4a](m4a.md). At that rate, 10,000 pictures would give tens of thousands of wrong pairs. So **a hash match alone is never more than `possible`**.

| Reading | Needs |
|---|---|
| *re-saved copy*, `likely` | hashes within M4a's limits; same shape within 1 %; reduced to 256 pixels and matched in brightness and contrast, the mean difference is ≤ 8 of 255 overall and ≤ 20 in the worst of 64 tiles |
| *looks alike*, `possible` | hashes match and that comparison fails |

The two difference limits are starting values. They are tuned on the development half and then frozen. The worst tile is what separates a re-saved copy from a second shot or another screenshot of one program. It also turns watermarked copies into *looks alike*, which is accepted. Cropping and partly decoded pictures come after this, and ship only if they pass the same check on the region that both have.

## Stage 4: texts

Signatures of 5-word sequences, keyed, kept only in the private journal, never in a report. Different versions of the scheme are never compared. Under 50 sequences, nothing is said.

| Reading | Needs |
|---|---|
| *nearly the same text*, `likely` | estimated overlap ≥ 90 %, no differing numbers, dates or ids, and neither text from OCR |
| *shares text*, `possible` | overlap ≥ 50 % |
| *same template*, `possible` | high overlap, but the numbers, dates or names differ |

A signature shows whoever has the journal that two files share text, and lets them test a guess. It is not anonymous. Deleting the journal removes it.

## When a stage is good enough

- **Split:** thresholds are chosen on one half of the source files and reported on the other. Everything made from one source stays in one half.
- **`proven`:** no false statement.
- **`likely`:** at most 1 wrong in 100, on at least 300 reported pairs for each reading. With fewer pairs or more errors, that reading is lowered to `possible`. No error in 300 still allows about 1 %.
- **Must not match:** shared headers and templates, pictures from one series, screenshots of one program, forms with other entries, invoices from one sender.
- **Indexes:** on small sets, compared with all pairs, to count what the indexes miss.
- **Speed:** 100,000 signatures in under 10 s, also when everything shares one beginning or block. Reading is timed separately.

## Cost

`--damaged` opens every file, not only those that share a size. Stage 1 reads each file's beginning and then only candidates in full. Stage 2 reads every file of 64 KB or more.

## After M6b

**M6c** adds versions, references and screenshots of documents. **M6d** may suggest a name across a *cut off*, *fragment* or *damaged variant* with one counterpart, for review and showing the source file. None of them is `likely` any more. *Looks alike*, *shares text* and `insufficient` never justify it. A file's own evidence that disagrees is shown beside the borrowed name, and neither wins silently. No name is borrowed in M6b.
