# Libraries and models, ranked

Deliverable 4. Versions, licences and sizes were read at the project's page, its registry or the installed package on 2026-12-26. Ranked by value to this project against cost, best first.

"Measured" marks what ran here. "Not run" means that I read about it only.

## Tier 1: adopt

| Rank | Library | For | Licence | Version | Size, needs | Notes |
|---:|---|---|---|---|---|---|
| 1 | **PDFium via `klippa-app/go-pdfium`** | PDF text, font sizes, metadata, page images for OCR | MIT; PDFium Apache-2.0 | 1.22.0, 16 Dec 2026 | WebAssembly mode needs no cgo or system library | PDFium **measured** through Python: 479 of 484 PDFs, median 7 ms. The Go wrapper was **not run**; it claims the sandboxed WebAssembly mode is about 2 times slower than native. Its default file access exposes the whole disk, so narrow it |
| 2 | **`gabriel-vasile/mimetype`** | File signatures | MIT | 1.4.17, 17 Dec 2026 | Pure Go | Not run. libmagic, the comparable approach, **measured** 97%. Confirm audio, OLE and WebP before adopting |
| 3 | **`richardlehane/mscfb` and `msoleps`** | Titles and streams in legacy Office files | Apache-2.0 | msoleps 1.0.6, Jan 2026 | Pure Go | Not run. The Python equivalent opened 259 of 259 files and found titles in 190. Small PowerPoint and Excel text readers took about 60 lines (`evidence/scripts/legacy.py`) |
| 4 | **A 17-weight ranker of your own** | Choosing the title | Yours | | About 150 lines of Go | **Measured** 51% against 23% |
| 5 | **PP-OCR small models with ONNX Runtime** | OCR | Apache-2.0; runtime MIT | RapidOCR 3.10.1 has PP-OCRv6 small | 32 MB of models, about 80 MB of runtime | **Measured** 0.43 s per image. From Go, use `yalue/onnxruntime_go` (MIT, 1.38.1), which needs cgo and the exact matching runtime library |

## Tier 2: adopt when the need appears

| Rank | Library | For | Licence | Constraint |
|---:|---|---|---|---|
| 6 | **ExifTool** 13.71 | Richest metadata reader | Not confirmed: the licence section did not load. Check before bundling | Perl or a bundled program. Keep one process running rather than starting it per file. Never forward all fields |
| 7 | **Apache Tika** 3.4.0 or 4.3.0 | Long tail: WordPerfect, `.msg`, old Office | Apache-2.0 | Java server. The compose file pins 3.2.3, from September 2025. CVE-2025-66516 affects tika-core up to 3.2.1, so 3.2.3 is past that one, but later releases harden the server further. 4.x and current tika-server need Java 17 |
| 8 | **Magika** | Files that lost their header | Apache-2.0 | 3 MB model. **Measured** 67% against 24% for libmagic there. Go options need ONNX Runtime and cgo; the official README calls Go a work in progress, though a `go/v1.0.0` tag exists |
| 9 | **`lingua-go`** 1.4.0 | Language detection | Apache-2.0 | Last release September 2023. The Python package of the same models takes 292 MB on disk; load only the languages needed |
| 10 | **Tesseract** 5 | OCR alternative | Apache-2.0 | Over 100 languages. Native install or cgo. Not run |
| 11 | **`go-landlock`** 0.11.2 | Blocking network and files for a worker | MIT | Linux only. TCP from ABI 4; UDP, so DNS, from ABI 10. Best-effort mode silently does nothing on old kernels |

## Tier 3: test before adopting

| Library or model | For | Licence | Size | Open question |
|---|---|---|---|---|
| `gliner_small-v2.1` | Names, companies, dates by label | Apache-2.0, English | 166M parameters; 183 MB as int8 ONNX | Does it beat patterns on invoices and letters? |
| `potion-base-8M` (Model2Vec) | Grouping related files | MIT | 7.6M parameters, about 30 MB | Rust port official, no Go port found. Similarity did not help ranking here |
| SigLIP 2 base | Labelling photos from a fixed list | Apache-2.0 | 0.4B parameters | Accuracy on personal photos |
| SmolVLM 256M | Captions for text-free photos | Apache-2.0, English | Under 1 GB GPU memory (claimed) | Quality and CPU speed |
| GROBID | Academic papers in bulk | Apache-2.0 | Java service; Windows not supported | Only for large paper collections. Best of seven tools at titles, 0.92 (demonstrated) |
| Xberg (formerly Kreuzberg) | One engine for 107 formats | MIT | Rust core, linked statically into Go through cgo | Could replace many extractors, or be a heavy dependency on a project renamed this year |

## Operating facts for the models

"?" means not established. GPU figures could not be measured here, and none is quoted.

| Model | Download | Peak memory | Cold start | Processor speed | Batches | Offline | From Go | From Rust |
|---|---|---|---|---|---|---|---|---|
| PP-OCRv6 small | 32 MB | 1.3 GB in Python, measured | 0.5 s, measured | 0.43 s per image, measured | Yes | Yes, models ship in the package | ONNX Runtime with cgo | `oar-ocr`, `paddle-ocr-rs` |
| Magika | 3 MB | 69 MB in Python, measured | 0.3 s, measured | 4 ms per file, measured | Yes | Yes | ONNX Runtime with cgo | Official crate |
| Title ranker | Under 1 KB | None | None | Under 10 ms, measured in Python | Not needed | Yes | Plain Go | Plain Rust |
| GLiNER small, int8 | 183 MB | ? | ? | ? | Yes | Yes, after download | ONNX Runtime with cgo | ONNX Runtime |
| potion-base-8M | About 30 MB | ? | ? | Very fast (claimed) | Yes | Yes, after download | Simple to port: table lookup and average | `model2vec-rs` |
| SigLIP 2 base | About 1.5 GB at full precision, by parameter count | ? | ? | ? | Yes | Yes, after download | ONNX Runtime with cgo | ONNX Runtime |
| SmolVLM 256M | ? | Under 1 GB of GPU memory (claimed) | ? | ? | ? | Yes, after download | Through a separate server | Through a separate server |

ONNX Runtime publishes builds for Windows, Linux and macOS, so the models travel; the cost is shipping one native library per platform.

## Avoid, and why

| Item | Reason |
|---|---|
| **PyMuPDF, MuPDF** | AGPL or a commercial licence. Used here only to experiment |
| **YAKE** | LGPL and GPL are both stated, and it did not help |
| **MobileCLIP2** weights | Apple's own `apple-amlr` licence. Read its terms before any use |
| **RAKE, topic models** | Poor fit, see the taxonomy |
| **`ledongthuc/pdf` as the only PDF reader** | 52% of PDFs gave any name. Newer version untested |

## Effect on packaging

The project builds today as one static 16 MB binary with cgo off. Ranks 1 to 4 keep that. Rank 5 is the first that breaks it, so OCR belongs in an **optional separate worker**, not in the main binary.

## Not established

- GPU speed and memory for any model.
- Cold start and CPU speed for GLiNER, SigLIP 2, SmolVLM and potion.
- Behaviour of any Tier 1 Go module on Windows and macOS.
