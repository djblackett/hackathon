# M3b · What the pilot tells us about useful names

**Keep M2 opt-in. Build better candidates for text the application can already read.** Five times the recovery engine offered a useful name while the shared M2 candidate pool was empty. On the 16 scored files where that pool produced a suggestion, the two frozen rankers picked exactly the same base every time. Changing the order of the existing options cannot repair those five misses.

[Aggregate results](../evaluation/results/m3b.json) · [M3a protocol](m3a.md) · [Frozen M2 comparison](m2.md)

## Evidence available

**Provisional, one reviewer.** The specified local autosave directory contained a matching draft and zero finalized exports. The normal M3a analysis reported human validation pending. The draft bound **29 answers to 30 originals**. It contained 27 completed ratings, one completed request for further inspection, one partial rating and one absent answer. The last three have no quality label. All tables below use the 27 rated originals unless explicitly labelled. A rating with an empty option list records an outcome for the workflow without establishing that the subject was unknowable.

A save defect could explain the gap. The UI offered candidate rating 5 (unidentifiable), but the server rejected completed ballots containing it. The browser then stopped saving subsequent changes. That value occurs on the unfinished item. This explains a possible interruption, not what the reviewer finally chose. I left the original autosave intact. Blank and unfinished answers contribute no grades. The repair preserves option 5 as unresolved and excludes it from positive votes and favourites. The M3a paired report skips such mixed cases, while the pilot analysis retains other resolved candidates. Notes, session identity, timings, documents, unblinding data and case-level scores stay local.

### Integrity and blinding

* Verified the M3a corpus version and M2 freeze, original-to-observation order, exact deduplication, family partitions, 80-case draw and method key. Recomputed the recipe-bound queue version, all 30 displayed packets including previews, option order and SHA-256 bindings, and all available answer bindings. Every pilot item came from a different extensionless test original. The 27 rated originals span nine grouped families.
* Rebuilt the Go evidence probe and replayed the 30 verified inputs in the M3a offline worker. All 120 method assignments, candidate pools, scores and actions reproduced, including silence. M1 client and native use different adapters. Rules and logistic use the same ranked client pool and fixed M2 weights. These are blinded top choices, excluding technical fallbacks and extensions. Whole-CLI plans were never graded.
* The packet carried opaque tokens, previews, candidate hashes and shuffled unique options. The local review page hides the options until reveal and never serves the method key, scores or external references. All 27 scored cases recorded reveal. That verifies the interface and data path. We cannot independently verify the reviewer's prior knowledge, access to the local key or how the preview was interpreted.

The pilot tests the extensionless proposal adapters. In whole-command M3a runs the recovery CLI also emits technical fallbacks. Those extra plans were outside this ballot. The proposal counts here refer to the reviewed naming paths. No renames were applied.

## Method comparison

The two rightmost quality distinctions matter. The M3a analysis counts grades 3–4 as **useful**. Grade 3 means accurate but insufficiently descriptive. Only grade 4 means **informative**. A shared suggestion gets one rating and each proposing method receives that rating. Options with no displayed engine owner are evaluated separately.

| Engine | Proposed on all 30 | Proposed on rated 27 | Useful | Rejected | Useful / proposed | Useful / 27 | Informative / 27 | Preferred |
|---|---:|---:|---:|---:|---:|---:|---:|---:|
| M1 client | 13 | 12 | 12 | 0 | 100% | 44.4% | 10 (37.0%) | 0 |
| M1 recovery | 22 | 21 | 21 | 0 | 100% | 77.8% | 13 (48.1%) | 2 |
| M2 rules | 17 | 16 | 16 | 0 | 100% | 59.3% | 14 (51.9%) | 1 |
| M2 offline logistic | 17 | 16 | 16 | 0 | 100% | 59.3% | 14 (51.9%) | 1 |

Credited useful names as a fraction of the 30 planned files are **12/30, 21/30, 16/30 and 16/30**. These are lower bounds on observed yield. The three excluded files remain outside the quality denominator. The 100% column is conditional on receiving a proposal and includes vague names. On the 21 rated files with any suggestion, useful coverage was 12/21, 21/21, 16/21 and 16/21.

Two files had explicit favourites. Recovery shared one with both M2 variants and held the other alone. There were no other explicit preference votes. There were **46 distinct displayed options** across documents, including seven audit alternatives. All 39 distinct engine-top options scored 3 or 4. All three misleading/incorrect ratings were on audit alternatives. The reviewer could accept several names on the same file. Treating each engine credit or each repeated name as independent would exaggerate the evidence.

**Paired findings.** Rules supplied a useful name on five cases missed by the client and lost one to it. Recovery covered every case covered by rules and added five. Among the 16 files where both recovery and rules named the file, rules received grade 4 against recovery's grade 3 five times. Recovery won that stricter comparison once. The other ten tied. The broader engine wins on availability. The narrower engine has a small descriptive-quality advantage on common ground.

### Abstention and confidence

| Method | Silent | Another useful choice was shown | No tested choice was shown |
|---|---:|---:|---:|
| Client | 15 | 9 | 6 |
| Recovery | 6 | 0 | 6 |
| Rules | 11 | 5 | 6 |
| Logistic | 11 | 5 | 6 |

There were zero explicit file-level unidentifiable judgements among completed decisions. **Correct abstentions remain unverified** for all four methods. Five image cases and one legacy document received no options from any method. Those six files cannot establish that silence was necessary. The additional inspection case gives no verdict. Silence on a file with a useful alternative is a missed opportunity, even when withholding an automatic action was prudent.

| M2 name band | Rated files | Useful proposals | Informative proposals |
|---|---:|---:|---:|
| High | 0 | — | — |
| Medium | 12 | 12/12 | 10/12 |
| Low | 4 | 4/4 | 4/4 |
| None | 11 | No proposal | No proposal |

**No high-confidence M2 accept was tested.** There is no human estimate of its false-accept risk. The medium and low names all cleared the M3a usefulness bar. Two medium names were insufficiently descriptive. M2 routed 11 useful suggestions to review, including nine informative ones. Four more informative suggestions were routed to extraction and one to possible escalation. These are opportunities to preserve a visible provisional suggestion while showing what evidence is missing. Review may still be warranted. No model was contacted.

Under the frozen M2 evaluation cutoffs, the client would pass 10 of its 12 proposals with zero grade 1–2 failures and two grade 3 weaknesses. Even the highest client score group contained two such weaknesses among seven. Recovery passed none at its 0.85 cutoff. Rules made zero accept decisions. Logistic had no frozen acceptance policy.

### Exploratory risk at matched coverage

Each cell gives the approximate **minimum score / count below grade 4**. All attainable cuts here have zero judged grade 1–2 errors. This stricter sensitivity analysis keeps the original grades. Scores use different units. Thresholds include full ties and matching counts can select different files.

| Files selected | Coverage of 27 | Client | Recovery | Rules | Logistic |
|---|---:|---:|---:|---:|---:|
| 2 | 7.4% | — | 0.66 / 2 | 7.60 / 0 | 0.719 / 0 |
| 7 | 25.9% | 0.95 / 2 | — | 4.22 / 0 | 0.392 / 0 |
| 10 | 37.0% | 0.82 / 2 | — | 3.30 / 1 | 0.378 / 2 |
| 12 | 44.4% | 0.70 / 2 | — | 2.62 / 1 | 0.347 / 2 |
| 16 | 59.3% | — | — | 0.35 / 2 | 0.337 / 2 |
| 21 | 77.8% | — | 0.56 / 8 | — | — |

Recovery ties 19 proposals at the lower score, so only two or 21 can be selected by a scalar threshold. The two higher-scored names were both vague. M2's low band did as well as medium under the broad rubric. There is little evidence for a monotone confidence relationship. Rules apply additional evidence gates beyond the raw score. One reviewer, correlated formats, missing decisions and zero observed top-choice rejections preclude calibration or a production cutoff change.

## Failure diagnosis

These examples describe the evidence and rating pattern without reproducing the documents, names or notes. Mechanistic explanations are hypotheses unless the recorded candidate pool resolves the question.

| Finding | Evidence and implication |
|---|---|
| Text present, candidates absent | All five recoverable M2 abstentions had text and an empty candidate pool. Two were PDFs with incomplete-parser signals, two were source files detected as plain text, one was tabular data. The alternative came from recovery. A reranker cannot select a name that never entered the pool. |
| PDF structure | Two papers yielded useful recovery names despite empty M2 pools. Two other PDFs produced informative M2 names despite partial-parser warnings. Look for page-one line continuity, heading boundaries and text-run fragmentation before increasing extraction budgets. A parser warning alone does not establish that OCR is needed. |
| Source identification and boilerplate | All five source files followed the plain-text route. Recovery reused the same base for three different originals. Many suggestions led with copyright material. The reviewer rated four of the five recovery names accurate but vague and one informative. This is a collision and specificity problem even when a name passes. All three rejected audit alternatives came from this group. |
| Short names and noisy alternatives | On three source files, a single-token M2 winner was informative. In the same category three additional pool choices were misleading. Two rejected alternatives were single tokens. Length alone cannot distinguish a useful identifier from an incidental code fragment. |
| Metadata and fallback evidence | An HTML case with a metadata conflict had a vague M2 choice and a more informative option outside its pool. The other conflict HTML case and a modern Office case produced informative rules names. A conflict flag helps decide when to inspect. It does not prove that metadata caused an error. In one other Office case all displayed names were vague. |
| Incomplete extraction or inadequate preview | A legacy Word case had only printable fragments available to the reviewer and no proposal. Two similar legacy files produced informative suggestions even with parser warnings. Five silent WebP cases had a decoded thumbnail and no semantic text suggestions. The inspection vote also concerned an image. A thumbnail cannot determine whether there is a uniquely nameable subject or whether the full image would help. |
| Ranking versus generation | Both M2 methods chose exactly the same 16 bases. One of two weak rules winners had a better rated alternative, outside the shared pool. No observed grade-4 alternative inside the pool beat a weak winner. Only a subset of lower-ranked options was shown, so the full candidate ceiling is unknown. |
| Unsupported diagnoses | No genuine unidentifiability was established. There was no confirmed false high-band acceptance, damaging truncation of a winning name or proven stale-metadata error. The pilot used intact extensionless copies. Deliberate damage and title contradictions are separate diagnostics. |

## Do the automated scores predict usefulness?

M2's synthetic labels supply required, optional and forbidden concepts. This corpus has **no independently adjudicated token lists**. I used the frozen predicate with available catalogue or filename reference words as a deliberately imperfect sensitivity check. NapierOne's numeric names were excluded. Repository metadata stayed outside the naming input.

* Of 46 unique displayed case/name pairs, 43 were useful and three rejected. All 46 passed the M2 consistency check. All three misleading alternatives therefore pass a mechanical shape screen.
* For 20 useful options with a reference, 10 shared at least one retained reference word, two covered them all, and zero passed the full synthetic predicate with the reference as required terms and empty optional/forbidden lists. Both rejected options with a reference missed all its terms. The positive pool is large enough to demonstrate missed alternatives. Two eligible negatives cannot establish specificity.
* A full catalogue title can describe a collection, a source filename can be terse, and translations and reasonable paraphrases need not share words. Two useful options exceeded 70 bytes. Keep token checks for exact identifiers with verified labels. Give separate credit for coherent phrasing, subject specificity, disambiguation within a directory and avoiding repeated boilerplate. Report informative coverage alongside broad usefulness.

### Sensitivity to the missing votes

Both rankers agree on all 30 top outcomes including silence. The one partially answered file could still change the quality of a shared suggestion. It cannot produce a ranking disagreement. The unanswered file has no displayed names. The inspection decision also has no displayed names. Neither top choice, preference nor a correct silence was imputed for any of these files. The proposal counts are known on all 30, and the coverage figures can be updated when the final export is recovered.

## Decision and next milestone

**M3c should improve structured evidence and candidate generation.** Keep rules opt-in, freeze the logistic comparator and preserve existing acceptance, privacy and copy safeguards. There is no pilot evidence to promote the statistical selector or relax automatic actions.

1. Add a bounded header and document-structure fallback when the shared pool is empty. Try coherent first-page lines for PDFs, column groups for tables, package and declaration evidence for source. Pass credible local recovery evidence into the shared pool with provenance and existing safety filters. Test this first on constructed inputs with known subjects.
2. Detect repeated boilerplate at collection level and test for duplicate base names before collision suffixes are applied. Retain short, distinctive subject terms. Use native recovery as the coverage comparator. Track preservation of existing good names and vetoes alongside recovery of empty pools. These changes can start now.
3. Improve the legacy Office preview and surface safe text when the parser is incomplete. Keep OCR for verified image-only text and defer general image understanding, local model analysis and further ranking work until a specific unresolved failure justifies them.

**No additional reviews are required to start development.** Completing the two unfinished cases would settle the administrative gap. One has no proposals. The other can affect a method's count by at most one. Neither can establish high-confidence safety or break the pilot tie between the M2 selectors.

Skip the routine remaining 50. If automatic acceptance becomes a release question, check the five remaining high-band cases first. Four are targeted diagnostics and one is in the ordinary continuation. One unsafe choice is actionable and five passes still cannot establish safety. For a ranker decision, begin with just the two ordinary disagreements. Six other disagreements are corruption or metadata diagnostics. The two sets do not overlap. Use a second independent reviewer only to resolve consequential disagreements or ambiguous evidence. Preserve a fresh holdout after making changes.

Keep the existing decisions as paired regression evidence. Use independent attachment-level descriptions to screen for drift and synthetic tests for extraction and duplicate-name regressions. A later blind AI assessor could flag disagreements on specifically licensed public material after rights and privacy review. Validate that assessor against human votes, keep its labels separate and send only contested cases to the owner. No AI inference, relay, remote analysis or production changes occurred here.

## Local reproduction and recovery

From the repository root, keep the M3a working directory intact. Do not rebuild the queue. The regular analyser requires a finalized export. The pilot command verifies source bytes, queue identity, candidate order, method assignments and frozen scores before writing the aggregate to the ignored private directory.

```sh
python3 -B evaluation/real/analyse.py
CGO_ENABLED=0 GOPROXY=off go build -o .m3/m3b-probe ./evaluation/probe
python3 -B evaluation/real/pilot.py --draft --probe .m3/m3b-probe
```

The draft flag is explicit and refuses to run when a final export exists. The queue and reviewer data stay in the ignored local workspace. The committed [aggregate snapshot](../evaluation/results/m3b.json) omits notes, identities, per-case data and private file bindings. The analysis estimates describe this one unfinished session. A finalized export supersedes them.

If the original export is available, place it in the existing queue-version folder shown by M3a. Otherwise, to recover the single unfinished session, stop the old server, then run

```sh
python3 evaluation/real/serve.py --resume
```

Open the printed private URL. It starts at the first unfinished decision. Recheck the partial case using your original judgement, decide the last case, and choose **Finalize & export**. Wait for export confirmation before closing. Preserve the inspection decision if further evidence is still needed. Stop the server, then run

```sh
python3 evaluation/real/analyse.py
python3 -B evaluation/real/pilot.py --probe .m3/m3b-probe
```

The latter requires one complete, version-matched 30-file session. Check the resulting local `.m3/pilot.json` status before replacing provisional numbers. The interface hid method identities and confidence during initial review. Preserve the remaining blind by avoiding the local answer key. Reviewing previously unblinded cases again cannot confer independent status.
