# M6b · Damaged and similar files

**Stage 1 is built: `relate --damaged` finds files that are the beginning of another, such as cut-off copies.** It states what it compared, and separately what that suggests. Damaged copies and fragments (stage 2) follow. Pictures and texts aren't compared yet. See the [plan](m6b-plan.md).

```sh
go run ./cmd/recovername relate --damaged ./recovered
go run ./cmd/recovername relate --damaged --report relations.json ./recovered
```

It reads only, renames and repairs nothing, and uses no model and no network. Without the flag, the report on 7,556 real files is byte for byte that of M6a.

## What it says

| Relation, `proven` | Means |
|---|---|
| `prefix-of` | every byte of the shorter file is the start of the longer one |
| `padded-prefix-of` | the same, leaving out 16 or more zeros at the end of the shorter file. The zeros were not compared |

| Reading "cut off" | When |
|---|---|
| `likely` | one counterpart; the shorter file's structure is broken; a JPEG, PNG or GIF reaches 4 KB past its header, and any other format is 64 KB or more |
| `possible` | no structural check for the format, and 64 KB or more |
| `insufficient` | two or more different files continue it |
| none | the shorter file is complete in itself, too short, or could not be checked |

- **A broken structure is a sign, not proof.** Some programs write files without an end marker.
- **A later edit looks the same.** If only an edited version of the original is present and it begins the same way, it is read as the counterpart. The report says this on every reading with one counterpart.
- **Nothing is inherited.** That A begins B and B begins C is a fact about bytes. Whether A or B was cut off is judged for each from its own structure.
- **Checked structures:** JPEG, PNG, GIF, ZIP (and so DOCX and the like), PDF, RIFF and MP4, in the disposable parser. RIFF and MP4 are checked by their stated sizes only.

## Measured

Files were made from 2,883 real files of a held-out half. The rules were fixed before that half was run.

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

## Speed and limits

100,000 signatures take 0.2 to 2.1 s, without reading files. The real collection took 0.5 s with the files in memory.

- **At most 1,000 different lengths** are checked against one beginning, and 2 million in all. With 100,000 files sharing their first 4 KB, 99,000 are left out and the report is marked incomplete. The same happens to 9,000 of 10,000.
- **More than 64 counterparts** are not sorted out; the reading is `insufficient`.
- **Reading:** `--damaged` reads the start and end of every file of 4 KB or more, and completely those that share a start. The journal does not keep this, so a second run reads again.
- **Not found:** damage anywhere but the end, lost beginnings, and fragments. That is stage 2.

**Windows:** the tests of `relate`, `parts`, `utils` and `app` pass natively. macOS was only checked by `go vet`.
