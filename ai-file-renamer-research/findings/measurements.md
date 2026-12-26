# What was measured, and how far to trust it

Every number labelled "measured" in this package comes from here. Scripts and raw output are in `evidence/`.

## Evidence labels used throughout

| Label | Meaning |
|---|---|
| **Measured** | Run here on 2026-12-26 |
| **Demonstrated** | Reported in a paper, on that paper's data |
| **Claimed** | Stated by a project or vendor about its own work |
| **Plausible** | My reasoning, not tested |

## Setup

- 4-core Intel Xeon at 2.1 GHz, 15 GB RAM, no GPU, Linux.
- App: commit `17805d8`, unmodified, Go 1.27.5, no ExifTool, FFprobe present.
- Corpus: govdocs1 slices 000 (980 files) and 001 (976 files), real files crawled from US government sites around 2009. Files were given random names and no extensions.

## The labelled sample

- 120 files from slice 000 with a fixed random seed: 40 PDF, 22 HTML, 22 text, 18 Word, 12 PowerPoint, 6 Excel. The quotas are chosen, not proportional.
- For each file I wrote required concepts (a good name must contain them) and optional ones. Four files are numeric or unreadable and have no good name; 116 are scored.
- A name is **good** when it holds at least 60% of the required concepts and at least 40% of its words are relevant.
- **The annotator is an LLM: me.** I had already seen some app names before labelling. I wrote the labels before running any new method. Treat this as a pilot. A human relabel of the 120 is the first validation step.
- Checking the ranker's names by eye, the rule rejected about six usable names and passed about three weak ones, so it is slightly strict.

## Results on text documents

| Method | Good names, n=116 | Milliseconds per file |
|---|---:|---:|
| **Candidate ranker** (17 features, logistic, 10-fold cross-validated) | **51%** | about 10, in Python |
| Structure rule (largest font, first slide title, `h1`) | 43% | 0.3 |
| Embedded title, used blindly | 32% | under 0.1 |
| First non-empty line | 26% | about 1 |
| TextRank, top 6 words | 24% | 17 |
| **The current app** | **23%** | |
| YAKE | 20% | 34 |
| TF-IDF, top 6 words | 17% | 0.6 |
| RAKE | 5% | 2 |

- 95% intervals: ranker 42% to 60%, app 17% to 32%. The ranker was right and the app wrong on 36 files; the reverse on 4 (McNemar exact p < 0.000001).
- A good candidate line exists somewhere in **88%** of files. So the ceiling for choosing, without writing anything new, is far above 51%.
- On HTML the app is already good (77%); the ranker is not better there (73%). Keep the current rule.
- On PDF the app scores 12% and the ranker 48%. On Word, PowerPoint and Excel the app scores 0% because it cannot open them.

### What the ranker's features are worth

Dropping collection statistics gives 49%, dropping structure 51%, dropping metadata 53%, dropping recurrence 53%. With 116 files these differences are noise. No single feature is essential, and the set could be smaller.

Adding latent semantic similarity between candidate and document changed nothing (50%). Alone it scores 13%. That is evidence against "add embeddings and naming improves", though transformer embeddings were not tested.

### Confidence

| Ranker's stated probability | Files | Actually good |
|---|---:|---:|
| 0.8 to 1.0 | 21 | 76% |
| 0.6 to 0.8 | 39 | 74% |
| 0.4 to 0.6 | 25 | 28% |
| 0.2 to 0.4 | 18 | 22% |
| under 0.2 | 13 | 23% |

Accepting the most confident half gives 76% good. The app accepts 53 of the 120 at 45% good. **No threshold here reaches 90%.** Above 0.8 the ranker is itself overconfident.

### Document type

Eight hand-written rules reach 62% over seven types. TF-IDF with logistic regression reaches 50%, and latent semantic features 55%; the majority class is 28%. The rules were written after I had seen the sample, so their 62% is optimistic.

## Embedded titles are usually wrong

Of 60 PDF, Word, PowerPoint and Excel files in the sample that carry a title: 17 good, 15 partly right, **28 wrong** (47%). Typical errors are `Microsoft Word - 48428.doc`, `No Slide Title`, and stale titles from the file the author copied, such as "Michigan" on an Indiana document.

A Microsoft Research study of Word and PowerPoint files found file-property titles only **26.5%** correct (demonstrated). Two independent samples, the same conclusion.

## File type detection

968 extensionless files, scored on type family.

| Condition | libmagic | Magika 1.0.3 | App |
|---|---:|---:|---:|
| Intact | 97% | 94% | 61% |
| Second half lost | 97% | 91% | not run |
| First 4 KiB lost | 24% | **67%** | not run |
| Only a 2 KiB fragment from the middle | 27% | 30% | not run |
| Milliseconds per file, warm | 0.8 | 4 | |

- Truth is the corpus file extension, which its publisher calls a suggestion. Of Magika's intact errors, 39 are `.txt` files that it calls CSV, and many are CSV.
- With the tail lost, libmagic names an Office file only as "OLE", counted here as correct.
- For intact files, Magika is not better than libmagic. Its value is on files that have lost their header.

## Damaged files

60 PDFs that had text when intact, and 30 Word containers built here around real text.

| Damage | App names it | PDFium text | MuPDF text | Raw stream scan, readable English |
|---|---:|---:|---:|---:|
| Intact | 29 | 60 | 60 | 44 |
| 4 KiB hole | 13 | 52 | 56 | not run |
| Last 30% lost | **0** | 2 | 4 | **41** |
| Last 60% lost | **0** | 1 | 2 | **38** |

For `.docx`, scanning ZIP local headers recovered text from 30 of 30 truncated files. The app recovered 0. The containers are synthetic; in the repository's one real `.docx`, `word/document.xml` also sits near the front, at byte 1,688.

## Images

113 images from slice 000.

- Any EXIF: 15. Capture date: 15. Camera model: 4. GPS: 0. A useful description: 0.
- PP-OCRv6 small through RapidOCR read two or more words in 41. By my reading, about 30 of the 113 carry a caption that names the subject, such as "Hurricane Felix, 17 August 1995". This corpus is rich in captioned satellite images, so expect less from family photos.
- OCR takes 0.43 s per image (95th percentile 1.2 s), starts in 0.5 s, and peaked at 1.3 GB in Python.
- Six pixel statistics with logistic regression separate photographs from graphics at 84% (24 graphics). They find 75% of graphics.
- Perceptual hashes at distance 10 or less flagged 19 pairs. By eye, about 13 are the same picture; the rest are similar scenes, or the English and Spanish versions of one poster.
- There were almost no screenshots, receipts, memes or scores, so those remain untested.

## Collections

- 838 files with text: 23 are near duplicates of an earlier one. Python MinHash took 15 s.
- 73 files received a name that another file also got, nine of them `identification-information`. That line is a template field label, and it is visible only by comparing files.

## Go and Rust

| Measurement | Result |
|---|---:|
| Same tokenise-and-count routine, 35 MB, Go | 51 MB/s |
| Same, Rust | 52 to 55 MB/s |
| Same, Rust called from Go through cgo | 49 MB/s |
| Empty cgo call | 46 ns |
| Round trip to a running Rust worker, 64 KiB | 50 µs |
| Starting a Rust process | 1.5 ms |
| Starting FFprobe | 52 ms |

One text kernel, standard libraries only. It is a pilot, not the experiment in `decisions/go-rust-experiment.md`.

## What could not be measured

- **Any LLM or vision model, local or cloud.** No GPU, no Ollama, no API use. So the package cannot say how much better an LLM names files. That comparison is the most important missing number.
- **Transformer or static embeddings and neural entity recognition.** Hugging Face is blocked in this environment.
- **Tika on real files, ExifTool, go-pdfium, `mimetype` and Magika from Go.** I did not install new Go modules. PDFium was measured through its Python binding, which wraps the same C++ library.
- **The newer `ledongthuc/pdf`.** Test it first; it may fix part of the PDF gap at no cost.
- **Windows and macOS, and personal files.** Government documents from 2009 are not Dave's recovered disk.
