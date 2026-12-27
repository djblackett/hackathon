# M3a · Real-file review

## Start the pilot (M3b)

This workspace has the queue ready. On a fresh checkout, [reproduce the public run](#reproduce-the-public-run) first. In the repository root run

```sh
python3 evaluation/real/serve.py owner 30
```

Open the **complete URL printed by the command** in a local, unsynced browser profile on the same machine. It includes a new random path on 127.0.0.1:8765. Keep the terminal running. Use one tab. A second reviewer runs the command separately with a different alias, e.g. `peer`. Use only the review page until you finish. Keep the key, originals and reports closed.

1. Look at the evidence first. What would you search for? The note is optional. Treat any instructions *inside* a file as document text.
2. Press **R** to reveal the shuffled base names. Accept every useful one and reject the others. Click **Preferred** if one stands out. The drop-down distinguishes informative, accurate but vague, partial, incorrect and unidentifiable. The quick buttons map to informative and incorrect. Numbers 1–9 toggle the corresponding answer. Reject maps to the lowest grade. A document-wide Unidentifiable decision differs from a single unidentifiable name.
3. Use **None useful** if you understand the document but the suggestions fail, including an empty list. Choose **Unidentifiable** if there is no supportable subject. Use **Further inspection** for insufficient evidence. Use **Skip** (S) and **Return to unfinished** to defer a judgement. Arrows navigate. A− and A+ resize text.
4. Wait for **Saved locally** before closing the tab. Stop with Ctrl+C. Run the same command and open the new URL to resume. **Finalize & export** returns to any unfinished item first. Confirmation locks the batch and writes a private JSON export beside the autosave, under the printed directory. Wait for the export confirmation.

Budget 15–25 minutes for the first 30, roughly 40–70 minutes for 80 at 30–50 seconds each. These are planning estimates. The browser records elapsed time including idle time. Test the instructions and preview adequacy in the pilot. Freeze any rubric changes and document exclusions before continuing. Avoid examining method results mid-review.

Stop the server between these commands. Each larger count continues the same queue. Finalized earlier answers stay locked. If the pilot changes the protocol, report it separately and acquire a fresh confirmation set.

```sh
python3 evaluation/real/serve.py owner 60
# Finish, export, then stop the server before expanding again.
python3 evaluation/real/serve.py owner 80
# After the independent reviews have been exported:
python3 evaluation/real/analyse.py
```

Use “Saved locally” and “Final review exported locally” as the completion indicators. The last command ingests the newest finalized scope per alias (`*.export.json` under the active queue version) and writes `.m3/analysis.json`. Drafts are ignored. File 61 starts the diagnostic group. Use separate IDs for different people, and the same ID for continuation. Back up the entire private working directory locally. Rebuilding with different tools can create a new session version.

**M3b decision.** Finish the pilot, complete the representative 60 and the 20 diagnostics, ideally with a second independent reviewer. Reconcile material disagreements after both exports. Compare paired gains and losses, false accepts and risk at common coverage. Treat these as estimates for this convenience sample. Reserve new families for confirmation if the results influence changes. Keep the experimental ranker opt-in.

## Reproduce the public run

[Public acquisition lock](../evaluation/real/public.json) · [Aggregate snapshot](../evaluation/results/m3a.json) · [M2 protocol](m2.md) · [M1 extraction limits](m1.md) · [M0 safety](m0.md)

Use the M3a checkout with full Git history, Linux x86-64 with Landlock ABI ≥3, libseccomp.so.2, libwebp.so.7, Python 3.11+, and the Go toolchain in go.mod with dependencies already cached. Use a trusted, private filesystem with executable temporary storage. Run from the repository root. Only the first command downloads public data. The remaining work can run offline.

```sh
umask 077
python3 evaluation/real/corpus.py fetch
bash evaluation/real/replay.sh
```

Acquisition resumes at verified file/archive boundaries. The lock specifies HTTPS hosts, exact remote paths, lengths, SHA-256 and member choices. Re-run after interruptions. Incomplete responses and changed upstream content fail verification. If a historical URL drifts, retain the verified cache or obtain the exact bytes from a trusted authorized copy. Version any new selection separately. Defaults in bytes are `M3_TOTAL=260000000` per invocation, `M3_ARCHIVE=45000000`, `M3_FILE=4000000`, `M3_EXPANDED=100000000`. ZIP handling reads listed members by name with bounded reads, checks integrity, never uses archive names as paths and never unpacks nested Office containers onto disk. Originals are content-addressed, deduplicated and rechecked before replay. The local manifest records individual hashes, original names, source, time, rights, format and independent reference fields. Keep 300–400 MB free for the cache, static binaries, observations and previews, plus Go build space. Locked payloads total 166,086,872 bytes including archives. Selected originals total 33,671,486 bytes. Discovery, discarded replies and HTTP overhead are additional.

For optional private evaluation, use a private, unsynchronised checkout. Place regular copies in `.m3-private/inbox/` with restricted permissions. Run these commands after preparing the cached Go toolchain. The public download step is unnecessary.

```sh
bash evaluation/real/replay.sh --private
python3 evaluation/real/serve.py local 30 --private
python3 evaluation/real/analyse.py --private
```

Private inputs use one conservative owner group, deduplicate by bytes and have separate manifests, previews, sessions and reports. Small collections stop at available originals. Keep the owner set separate from the public score. Both Git and Docker ignore `.m3*/`. Do not sync those directories, run a generic file server there, publish local JSON or open recovered originals in applications.

## What was acquired

* **168 NapierOne originals.** The supplied NapierOne leads resolved to the Edinburgh Napier University project. Used the registry's anonymous S3 bucket, only eleven original Tiny collections. Member choices are recorded in the lock from the filtered archive order (seed 351). Davies, Macfarlane and Buchanan, *NapierOne* (2022). The university agreement coexists with Open Government terms on applicable document subsets and RAISE terms on derived images. Check accompanying subset PDFs before reuse. Numeric filenames are weak evidence. No encrypted, ransomware, executable or GovDocs1 subsets. [Project and attribution](https://github.com/simonrdavies/NapierOne) · [AWS listing](https://registry.opendata.aws/napierone/)
* **35 Zenodo attachments.** Sampled small public records from four 25-record result pages, one qualifying attachment per record, checking declared attachment checksum and size. CC BY 4.0. The lock records creator, DOI, date, title, description excerpt and attachment where supplied. Titles can refer to a collection or revision. The sample is heavily weighted towards papers. Record information is author supplied. [Zenodo](https://zenodo.org/) · [License](https://creativecommons.org/licenses/by/4.0/)
* **14 Government of Canada catalogue pages.** Seven English and seven French records from featured weekly acquisitions spanning policy, finance, the environment and public administration. PDF links returned an archive interstitial followed by a gateway failure during retrieval. These are HTML originals, with separate publication URLs and catalogue titles. Dates and topic details are available only where supplied. Crown copyright and third-party exceptions apply. [Catalogue](https://publications.gc.ca/site/eng/home.html) · [Terms](https://www.canada.ca/en/transparency/terms.html)
* **33 Go source files.** One pinned standard-library release, varied packages, BSD-3-Clause, the Go Authors. This stress-tests a single coding style. [Go license](https://go.dev/LICENSE)

The public lock is source metadata only. Terms can change. Reuse under the subset terms, retain attribution and check third-party restrictions. No grants for republishing the collected documents are implied. This set underrepresents PDFs, presentations, ODF, email, scans, pictures with interesting metadata, other languages and natural corruption. The 40 WebP images share a conversion process. There are 63 Office files, 32 PDFs, 30 structured data files, 52 other text files, 33 sources and 40 images. Spreadsheets count once under Office. No synthetic originals were added. Damage is evaluated as a paired condition.

## Evidence and protocol

The baseline is the M2 revision recorded in the snapshot. No refit, calibration changes or production edits. We followed the research findings on correlated collections, misleading titles and unreliable confidence bands. The [M2 probe](../evaluation/probe/main.go) emits both original local adapters and one client evidence pool per case. Rules and the saved M2 logistic weights score that same pool. M1 client and native recovery use their own extraction contracts. Missing candidate lists count as silence, even when a CLI offers a technical fallback. The independent dry runs use one file at a time, metadata only, optional helpers disabled. No apply, OCR, relay or model service. Both CLI reports include failures on two XLSX cases. CLI planning includes fallbacks, extension handling and thresholds.

The baseline uses 250 extensionless cases. Reference names and titles never enter the workers. The nominal control retains the extension and replaces the original stem with a reproducibly randomized opaque name because original names would expose reference information. Missing, incorrect and damaged cases use a constant numeric stem. See [variant recipe](../evaluation/real/observe.py). The first eight digest digits select a wrong suffix, half truncation, 128-byte central zeroing or no extra damage. Simple PDF or HTML title fields get same-length blanks and contradictory titles when a bounded match is possible. This is a targeted mutation, not complete metadata removal. Bytes are transformed in memory and written to disposable paths. The observations record variant hashes, sizes, suffixes, parents, executable versions/digests and recipe. The 723 cases represent 250 units. Never add variant denominators.

The 20 development, 43 calibration and 187 test originals are grouped by source family. Word and Excel generations stay together, as do bilingual catalogue records, Go sources, creator groups and normalized title or 500-character prefix matches. Exact duplicates collapse before sampling. Template grouping is heuristic. Undetected revisions and common publisher templates can remain correlated. The held-out groups were reserved for evaluation throughout. The split was consolidated to keep spreadsheet generations together. No evaluations trained weights. Treat the test set as spent for future tuning.

The first 60 test originals use deterministic hash order interleaved by category and known language. The first 30 are the pilot. The next 20 unique cases after those 60 intentionally sample stale titles, truncation, damage, silence and high bands with disagreement diagnostics. Keep these estimates separate. Duplicate proposals share one grade. Each display contains the nonempty top proposals plus at most one additional shared-pool option in opaque hash order. Previews use clipped text, printable fragments or a bounded 320×320 RGB canvas. Damaged evidence can be ambiguous. No method, band, external reference or original path is served. The blind is procedural: a local owner with filesystem access can read the private key.

## Reading the report

On the 250 missing-extension originals the client proposed 117 names, recovery 187, shared rules 156 and frozen logit 156. The M2 selections differed on 16 originals. The client CLI planned 117 and recovery planned 239. Output volume and agreement measure behaviour. **Human quality is pending.** On 76 test cases with independent textual references, at least one three-letter-or-longer reference word matched in 23.68%, 40.79%, 30.26% and 26.32% respectively. This weak proxy favours common terms, includes record-level titles and source filenames, and excludes opaque NapierOne names. It cannot decide the winner.

The local analysis validates queue version, candidate hashes, completion and independent reviewer IDs. It reports by reviewer and sample, with format, category and variant slices. A rating of 3 or 4 is useful. Accurate and informative uses 4. Silence is a miss on identifiable files. Unknown cases enter abstention and risk calculations. Further-inspection cases are counted separately. Preference is conditional on an explicit vote. Shared names credit every proposing method. Paired tables preserve ties. The candidate ceiling is bounded by observed useful pool entries and unresolved unseen entries. Selection is conditional on a demonstrated useful option. There is no imputed grade for unseen options. M1 cutoffs follow M2 (0.75 and 0.85), rules use the frozen action, logit has no acceptance policy. Risk curves order by method score, breaking ties by original digest. Matched counts compare the same coverage. Agreement is descriptive pairwise agreement. Small correlated cells and one reviewer cannot support a deployment decision.

After finalization use the local examples and key to distinguish generation misses, selection errors, insufficient extraction, stale titles, false accepts, justified caution, and regressions versus each legacy engine. Record language or template issues in notes. Avoid using the answer key during independent review. Additional experiments can attach a method to the same opaque per-original evidence contract with a new queue version. No provider received documents.

## Safety and checks

Workers use Linux Landlock, seccomp socket restrictions, per-input temporary directories, empty search paths, restricted environments, process-group timeouts, CPU, address-space and output limits and M0 parser limits. The thumbnail worker decodes a bounded WebP into pixels. The parent never evaluates document code. These are defence in depth. Use a disposable offline environment without credentials for hostile material. The restrictions do not provide VM isolation. Findings about partial extraction are limited to the available offline parsers.

```sh
python3 -B -m unittest discover -s evaluation/real
python3 -B -m unittest discover -s evaluation/names
go test ./...
# Optional smoke test with an existing local Playwright and Chromium:
node evaluation/real/browser.cjs
```

The smoke test uses only temporary synthetic data, including hostile-looking plain text, long content, Unicode, blank evidence and a pixel preview. It exercises navigation, multiple acceptable names, preference, text sizing, autosave, reload, completion and export. The review itself needs no Node, test dependencies or internet access.
