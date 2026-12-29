# M6c.3 · Plan: pictures that look alike

**Status: built, see [M6c.3](m6c-3.md).** This is the plan as it was approved. One part was left out: pictures that differ in one place aren't called edited, because a movement in front of a fixed camera looks the same.

M6c.3 would find re-saved, resized, cropped, edited and partly damaged copies of a picture among recovered files.

**Recommendation:** build re-saved and resized copies first. Crops and damaged pictures follow only if that step meets its target. Use no model and no new library.

## The problem to solve first

The hashes of [M4a](m4a.md) matched 65 of 51,040 unrelated pairs. Among 10,000 pictures, that rate means about 60,000 wrong pairs. **So a hash may only suggest a pair. A second check, on the pictures themselves, has to decide.**

## What would be reported

| Fact | How it is checked |
|---|---|
| `same-pixels` | the decoded pictures are equal. Only this can be `proven` |
| `looks-like` | the difference after matching size and brightness, for the whole and for the worst of 64 tiles |
| `shows-part-of` | the same for the region that both have, with its place and size |

| Reading, `possible` at most to begin with | Needs |
|---|---|
| saved again, or resized | small differences everywhere |
| cropped | one picture fits inside the other |
| edited | large differences in few tiles, and nearly none elsewhere |
| partly damaged | equal down to one row, then grey, shifted or random |
| unclear, `insufficient` | several pictures fit, or the picture has too little detail |

**Not said:** which picture is the original, who is in it, or that two photos show the same scene. Two shots of a series aren't copies.

## Steps

| Step | Builds | Goes on if, on held-out pictures |
|---|---|---|
| **1. Saved again** | reuse the hashes in `internal/imaging`; look them up by parts of the hash, not by all pairs; compare reduced pictures of 256 pixels in the disposable worker | at most 1 % of the reported pairs are wrong and at least 90 % of re-saved copies are found |
| **2. Turned and mirrored** | the eight positions, and the stored orientation | no more wrong pairs than in step 1 |
| **3. Damaged** | decode as far as possible, as M4a does, and compare only the rows that were read | at least 80 % found when half of the picture is left |
| **4. Cropped** | hashes of overlapping tiles, then the best fitting place | at least 70 % found when half of the area is left |
| **5. Edited** | a map of the tiles that differ | the edited area is found, and two shots of a series aren't called edits |

Each step can ship alone. A step that misses its target is documented and left out.

## Pictures that would mislead

| Kind | Why | Guard |
|---|---|---|
| screenshots of one program | same frame, other content | the worst tile decides. Text recognised by `analyze` must not contradict |
| scanned pages and forms | mostly white | too little detail gives `insufficient`. `relate --text` is better there |
| shots of a series | nearly equal | a test set of its own, and no reading above `possible` |
| icons, logos, blank pictures | equal by chance | a least amount of detail |
| one stock picture in many files | a large group | told once as a group |

## Limits and safety

- **Only with `relate --pictures`.** Without it, reports stay as they are.
- **Decoding stays in the disposable worker**, with the present limits for size, time and memory.
- **The reduced pictures are private.** 256 pixels can show a face. They stay in memory for one run and are never written to a report. The journal keeps only hashes, if one is named.
- **`--memory` covers hashes and reduced pictures.** At 64 KB each, 512 MB hold about 8,000, so they are read again for the pairs that need them.
- **Nothing is passed along a chain.** A picture joins a group only by comparison with its first member.
- **Work is bounded:** counterparts for one picture, pairs in all, and time. What is left out is counted.

## How it would be judged

| Set | Contents |
|---|---|
| Copies | public pictures saved again by several programs: other formats, qualities 30 to 95, sizes 25 to 200 % |
| Changes | crops, turns, text added, covered areas, other brightness |
| Damage | cut-off, overwritten and lost blocks, as in [M6b](m6b.md) |
| Must not match | shots of a series, screenshots of one program, filled-in forms, maps and charts of one kind |

- **All pictures from one source stay in one half,** and series aren't split. The pictures of M4a have been seen and are for development only.
- **Rules are committed before the held-out half is opened.**
- **`likely` needs** 300 independent pairs with at most 1 % wrong, counted by source picture and not by copy.
- **Speed:** 100,000 made-up hashes in under 10 s, including one picture stored 100,000 times and many hashes that nearly agree.

## Not part of it

Recognising people or places, search by description, embeddings, videos, repairing pictures, names from relations (M6d) and whole projects (M6e).

## To decide

**Is it acceptable to hold reduced pictures in memory during a run?** I'd say yes: `analyze` already decodes the same pictures, and nothing would be written. Without them, only hashes are left, and those give too many wrong pairs.
