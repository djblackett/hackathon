# M6b · Damaged and similar files

**`relate --damaged` finds files that are the beginning of another, and files that hold many of the same parts.** It states what it compared, and separately what that suggests.

**No reading is stronger than `possible`.** Cut-off copies were `likely` until [M6c.1](m6c-1.md#corrections-to-m6b) showed that an ordinary later edit passes for the original almost every time. The equal bytes are still `proven`. Texts are compared by [`relate --text`](m6c-1.md); pictures aren't compared yet. See the [plan](m6b-plan.md).

```sh
go run ./cmd/recovername relate --damaged ./recovered
go run ./cmd/recovername relate --damaged --report relations.json ./recovered
go run ./cmd/recovername relate --damaged --inspect ./recovered          # also inside documents and archives
go run ./cmd/recovername relate --damaged --from names.json              # reads the files to confirm the report
```

It reads only, renames and repairs nothing, and uses no model and no network. Without the flag, the report on 7,556 real files is byte for byte that of M6a. `--budget` and Ctrl-C end a run with a report that says what was left out.

## Stage 1: cut-off copies

| Relation, `proven` | Means |
|---|---|
| `prefix-of` | every byte of the shorter file is the start of the longer one |
| `padded-prefix-of` | the same, leaving out 16 or more zeros at the end of the shorter file. The zeros were not compared |

| Reading "cut off" | When |
|---|---|
| `possible` | one counterpart. Either the shorter file's structure is broken, and a JPEG, PNG or GIF reaches 4 KB past its header while any other format has 64 KB; or its format has no structural check, and it has 64 KB |
| `insufficient` | two or more different files continue it |
| none | the shorter file is complete in itself, too short, or could not be checked |

- **A broken structure is a sign, not proof.** Some programs write files without an end marker.
- **A later edit looks the same.** If only an edited version of the original is present and it begins the same way, it is read as the counterpart. The report says this on every reading with one counterpart.
- **Nothing is inherited.** That A begins B and B begins C is a fact about bytes. Whether A or B was cut off is judged for each from its own structure.
- **Checked structures:** JPEG, PNG, GIF, ZIP (and so DOCX and the like), PDF, RIFF and MP4, in the disposable parser. RIFF and MP4 are checked by their stated sizes only.

### Measured

Files were made from 2,883 real files of a held-out half. The rules were fixed before that half was run. **These are the measurements of M6b, when such readings could be `likely`.** They are now `possible`; the facts are unchanged.

| Held-out half | Result |
|---|---|
| Facts reported | 2,403, none false. 2 cuts with fewer than 16 padding zeros were not found |
| `likely` readings, without later-edit cases | 8 wrong of 1,443: **0.55 %** observed, **at most 1.00 %** with 95 % confidence |
| `likely` readings, later-edit cases counted as wrong | 158 of 1,593: **9.9 %**, at most 11.2 % |
| Two files continue the cut file | `insufficient` in 185 of 209, no reading in the other 24 |
| Only a file that parts earlier | nothing reported |
| `possible` readings | 24 right, 9 wrong |

**What this does and does not show.** The observed rate meets the target of 1 in 100, and the upper bound only just reaches it. Both count the later-edit cases apart, because no comparison of bytes can decide them. How often a real collection holds a later edit and not the original is unknown, and the 9.9 % follows from how many such cases I made. The bound also treats pairs as independent, while some source files derive from one another. **It is not established that fewer than 1 in 100 readings are wrong on your files.**

- **The 8 wrong readings:** 7 sources were themselves already cut off before data was appended to them, and 1 cut file matched a different real file.
- **Recall:** of cut JPEG, PNG and GIF files with 4 KB or more, 1,396 of 1,416 were read as `likely`. Text and other unchecked formats get `possible` or only the fact. 111 cut files under 4 KB were not examined.
- **Real files as they are:** 94 facts, none false; 1 `likely` and 75 `insufficient` readings. Most are test fixtures where two damaged variants continue one file and the intact one is absent. These readings could not be judged.

[Results](../evaluation/results/m6b.json). Repeat with `python3 -I evaluation/relate/cuts.py dev`, `held` and `real`.

## Stage 2: damaged copies and fragments

Files of 64 KB or more are cut into parts of about 8 KB, at places that depend on the bytes themselves, so inserted or deleted bytes disturb only nearby parts. The relation is `shares-segments`, `proven`: the equal ranges have equal checksums, and up to 16 are listed. Blank and repetitive parts, and parts that more than 20 files hold, don't count.

| Reading | When | Strength |
|---|---|---|
| damaged copy | at least half of **both** files is shared, in the same order; only this file shows damage | `possible` |
| fragment | 80 % of the smaller file is in one at least twice its size, and it doesn't start like a file of a checked format | `possible` |
| perhaps from one file that is not here | both files show damage, and at least half of the larger one is shared in the same order. It has no direction | `possible` |
| related | at least 25 % of the smaller file and 32 KB are shared | `possible` |
| `insufficient` | two counterparts account for the file about equally | — |

**Damage** means a broken structure (PNG checksums are now checked too), or a run of zeros where the other file has other bytes. A damaged file doesn't compete with one that shows no damage.

### Why damaged copies are not `likely`

The rules were adjusted on the development half and then frozen. On the held-out half, **9 of 708 damaged-copy readings were wrong: 1.27 % observed, at most 2.2 % with 95 % confidence.** The target was 1 %, so the reading was lowered to `possible`, as the plan required. The development half had shown 0.29 %, which is why a held-out half is needed. All 9 were two damaged variants of a file that was absent, where one variant's damage can't be seen. No rule was changed to fit them.

**Fragments** were lowered earlier, on the development half. A whole file packed into a larger one looks the same as a piece broken off it, and there were too few pairs to meet the 300 required.

### What is found

| Damage, held-out half | Reported with its intact file | Not found |
|---|---:|---:|
| one hole | 332 | 6 |
| several holes | 235 | 12 |
| overwritten part | 100 | 4 |
| inserted bytes | 97 | 8 |
| deleted bytes | 131 | 1 |
| lost beginning | 98 | 2 |
| fragment | 294 | 12 |

All 1,800 facts were checked against the files; none was false. These counts include readings at `possible`; one further pair pointed at another file. On the real collection: 133 relations, none with a false range, which could not be judged further.

**Not found:** files under 64 KB, changes inside compressed data where one edit changes all that follows (re-saved ZIP or DOCX), and pairs that share less than a quarter.

[Results](../evaluation/results/m6b.json). Repeat with `python3 -I evaluation/relate/pieces.py dev`, `held` and `real`.

## Speed, memory and limits

| 7,556 real files, 2.3 GB, in memory | Time | Peak memory | Report |
|---|---:|---:|---:|
| plain | 0.2 s | 36 MB | 0.46 MB |
| `--damaged` | 2.4 s | 67 MB | 0.65 MB |
| `--damaged --inspect` | 3.8 s | 80 MB | 0.80 MB |

Comparing 100,000 signatures, without reading, took 0.2 to 2.1 s for beginnings and 0.5 to 2.5 s for files of 16 parts, including one template shared by all. Cutting runs at about 500 MB/s per core, so a first run on a hard disk is as slow as the disk.

- **At most 1,000 different lengths** are checked against one beginning, and 2 million in all. With 100,000 files sharing their first 4 KB, 99,000 are left out; with 10,000, 9,000. The report is marked incomplete.
- **`--memory`, 512 MB by default, bounds what is cut into parts,** in path order: about 20 GB of files, at 200 bytes for a part of 8 KB. The rest is counted as not compared. Less is used when the computer has little left.
- **At most 8 counterparts** are kept for a file, and 64 for a beginning. These are not reported as incomplete.
- **No parts are kept for the next run.** `--journal` covers `--inspect` and `--text`.

**Windows:** the tests of `relate`, `parts`, `utils`, `chunk` and `app` pass natively. macOS was only checked by `go vet`.

## Privacy

Part checksums stay in memory: they are written to no report and no journal. A report with `--damaged` adds the lengths and places of equal ranges, which show how much two files have in common. Treat it as private, as before.

## For M6c and M6d

| Relation | May it support a name later? |
|---|---|
| cut-off copy, damaged copy or fragment, `possible` | only as a suggestion for review, never alone |
| related, `insufficient`, or a fact without a reading | no |

A borrowed name would carry the relation, its strength and the source file. The file's own evidence is shown beside it, and neither wins silently. Nothing is borrowed today.

**M6c** should start with order and identity of documents: stored revision, dates and ids in one place, and stated numbers such as invoice numbers, sealed like ids. It needs a held-out set from the start and should not treat shared parts as versions. A stronger damaged-copy reading would need better damage detection and **new** held-out files, since the present half has now been seen.
