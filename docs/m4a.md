# M4a · Local image analysis, and whether to use Rust

**Stay with pure Go.** Rust was about twice as fast on the same work, and that gain survives end to end. It saves about 10 seconds per 10,000 mixed images, though, and Go already provides the crash isolation that a Rust worker would add. The planned OCR and model steps will probably cost far more than this stage. Rust remains benchmark code, with [conditions for reopening the question](#recommendation).

**The new analysis finds duplicates and damage well. It does not name pictures.** All 40 WebP files that M3.5 could not name now decode, and none of them gained a name. Pixels alone do not say what a picture shows.

[Benchmark data](../evaluation/results/m4a.json) · [Quality data](../evaluation/results/m4a-quality.json) · [M3.5](m3.5.md)

## Try it

```sh
go run ./cmd/recovername images ./pictures            # read-only report
go run ./cmd/recovername images --json ./pictures     # treat as private
go run ./cmd/client --image-analysis --explain photo.webp
```

Both are opt-in and local. Nothing is renamed or sent, and no model is used. Defaults did not change: old and new builds of both CLIs gave the same plans and reports on 897 files, ignoring timings and numbering that already depends on worker order.

## Formats

| Format | Identified | Stored details | Full decode | Recovery when truncated |
|---|---|---|---|---|
| JPEG | yes | EXIF, XMP, IPTC, comments | yes | yes; progressive files drop the broken scan |
| PNG | yes | EXIF, XMP, text | yes | yes |
| WebP | yes | EXIF, XMP | yes, first frame | most files |
| GIF | yes | comments | yes, first frame | first frame, unless very little is left |
| BMP | yes | size only | yes | yes |
| TIFF | yes | EXIF | common compressions | no |
| ICO | yes | size only | largest PNG or BMP entry | no |
| HEIC, AVIF | yes | EXIF, XMP | **no** | no |

HEIC and AVIF need a large native decoder, so they are reported as `unsupported` and routed to `decoder`. Analysis runs on every format that decodes, using a copy reduced to at most 1024 pixels a side.

**Limits per file:** 64 MiB read, 100 million pixels, 192 MiB estimated decode memory, 30 seconds. Each worker is a separate process that is killed if it exceeds its time or memory limit. Oversized headers are refused before any pixels are allocated.

## What it reports

- **Observed:** format, size, orientation, transparency, colours, brightness, contrast, sharpness, edges, flat areas, text-like texture, and perceptual hashes. Location is reported only as present, never copied.
- **Embedded:** titles, descriptions and comments, with their source field.
- **Inferred:** `photographic`, `screenshot`, `scanned-document` or `document-page`, with a score and reasons. Most pictures get no category.
- **Next step:** `ocr`, `semantic`, `recover`, `decoder`, `inspect` or `none`.

Only stored titles and descriptions become naming evidence. Later OCR, object, scene, CLIP or vision-language producers can add `Inference` records with a producer, score, reasons and region without changing the format. They must emit an `evidence.Fact` to influence a name.

## Quality

1,090 files: 340 independent, 672 derived from them, 78 generated.

| Question | Result |
|---|---|
| Real files decoded | 327 of 340. The other 13 are PNGs cut at 1 MiB before we received them; the standard decoder rejects all 13 and recovery reads part of each |
| Resized, recompressed, converted, brightened or grey copies matched | 40 of 40 for each kind |
| Copies cropped by 5% matched | 9 of 40 |
| Mirrored or rotated copies matched | 0 of 80, by design |
| Unrelated pairs that matched | 65 of 51,040, not inspected; some may be real copies |
| Deliberately damaged files partly recovered | JPEG 55 of 60, PNG 30 of 30, WebP 26 of 60, GIF 18 of 30, BMP 18 of 30, TIFF 0 of 30 |
| Hostile files (bombs, false extensions, random bytes) | 11 of 11 handled as expected |
| Known screenshots, scans, pages, camera photos | 61 of 61 correct |
| Icons left without a category | 20 of 20 |

The category result is **not validation**. The rules were tuned on similar generated files, and the camera sample is 11 pictures. Categories on the other real files have not been checked by anyone.

**Undetected damage.** Overwritten bytes can decode without an error and are then reported as `decoded`. This happened in 12 of the BMP files, 11 WebP and 2 JPEG.

**Effect on the product:**

- **Duplicates:** clear improvement. Near-copies across formats and sizes are now grouped.
- **Naming:** almost none. Five title fields were found across the 340 files. All six EXIF descriptions were camera boilerplate and are ignored.
- **Routing:** promising but unproven. It suggests OCR for 133 of 340 files and for all generated text images. Only OCR results can show whether that is right.

## Go against Rust

Intel i7-12700K, WSL2 with 20 logical CPUs and 31 GB of memory visible, Go 1.27.5, Rust 1.90.0. CPU only. Rust used `opt-level=3`, full link-time optimisation and one codegen unit. Exact versions and flags are in the data file.

### A. Same algorithm, same pixels

Every measurement was bit-identical in both languages. Times are totals for 12 pictures on one thread.

| Step | Go ms | Rust ms | Go ÷ Rust, median | Rust with AVX2 ms |
|---|---:|---:|---:|---:|
| Resize to 1024 | 136.1 | 85.8 | 1.6 | 94.5 |
| Thumbnail to 256 | 84.8 | 45.4 | 1.9 | 47.0 |
| Grayscale | 47.6 | 29.4 | 1.7 | 15.2 |
| Brightness histogram | 3.8 | 3.6 | 1.1 | 3.6 |
| Colour histogram | 17.5 | 11.8 | 1.5 | 11.8 |
| Dominant colours | 17.7 | 11.9 | 1.5 | 11.8 |
| Perceptual hash | 2.1 | 1.2 | 1.9 | 1.0 |
| Edges | 17.8 | 4.7 | 3.8 | 2.2 |
| Blur | 4.9 | 3.0 | 1.7 | 1.1 |
| Text-like texture | 15.9 | 4.5 | 3.5 | 1.1 |
| **All combined** | **212.1** | **120.3** | **1.8** | **118.0** |

Building Go for AVX2 (`GOAMD64=v3`) changed nothing useful. Rust gains a lot from it on the small loops, but almost nothing overall because resizing dominates.

### B. Each ecosystem's own libraries

Mean milliseconds per file on one thread. "Analyse" is decode plus all measurements.

| Files | Go decode | Rust decode | Go analyse | Rust analyse |
|---|---:|---:|---:|---:|
| JPEG, web | 5.5 | 2.2 | 10.7 | 5.1 |
| JPEG, 12 MP | 89.3 | 37.7 | 151.6 | 57.5 |
| JPEG, progressive 12 MP | 189.1 | 82.2 | 247.0 | 100.1 |
| PNG, web | 6.4 | 1.7 | 10.3 | 3.8 |
| PNG, screenshot | 13.1 | 3.1 | 26.4 | 11.5 |
| WebP, lossy | 16.3 | 14.6 | 32.6 | 22.7 |
| WebP, transparent | 8.6 | 8.2 | 15.9 | 11.8 |
| GIF | 0.7 | 0.6 | 3.0 | 1.9 |
| TIFF scan | 36.1 | 16.4 | 54.3 | 28.1 |

PNG, GIF and TIFF output was identical. JPEG and WebP decoders round differently: perceptual hashes differed by at most 2 of 64 bits. Rust's SIMD resizer (`fast_image_resize`) took 6.9 ms on a 12 MP photo against 16.3 ms for the shared algorithm, but it is a different filter and moved hashes by up to 4 bits.

### End to end

416 distinct files, read from disk and fully analysed. Larger counts repeat files, so they measure throughput and not variety.

| Threads | Images | Go images/s | Rust images/s | Go median / p95 ms | Rust median / p95 ms | Go peak MB | Rust peak MB |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 1 | 412 | 50 | 109 | 10.4 / 68 | 4.2 / 29 | 136 | 80 |
| 2 | 412 | 98 | 213 | 10.6 / 68 | 4.2 / 30 | 194 | 120 |
| 4 | 1,000 | 184 | 397 | 11.2 / 71 | 4.5 / 32 | 292 | 239 |
| 8 | 100 | 252 | 606 | 9.5 / 134 | 3.8 / 49 | 364 | 180 |
| 8 | 1,000 | 314 | 631 | 12.0 / 82 | 5.2 / 39 | 421 | 384 |
| 12 | 1,000 | 379 | 788 | 14.9 / 106 | 6.7 / 47 | 558 | 471 |
| 20 | 1,000 | 450 | 835 | 20.3 / 145 | 9.4 / 84 | 865 | 629 |
| 16 | 10,000 | 466 | 897 | 17.5 / 117 | 8.2 / 56 | 740 | 957 |

- **10,000 images:** 21.4 s in Go, 11.2 s in Rust. Repeat runs differed by about 2%.
- **CPU per image, 8 threads:** 24.0 ms in Go, 12.0 ms in Rust.
- **Pictures of 24 to 48 MP, one thread:** 350 ms against 131 ms per image, the largest gap at 2.7 times.
- **Allocation per image:** 273 allocations and 5.4 MB in Go, 69 and 6.2 MB in Rust.
- **Memory limit:** `GOMEMLIMIT=256MiB` held Go to 255 MB at 8 threads and cost 3% in speed.
- **Storage:** clearing the page cache changed nothing measurable, so decoding is the bottleneck. The Windows host may still have cached the data, so this is not a true cold-disk test.
- **First image in a new process:** 35.6 ms in Go and 25.6 ms in Rust for a file that takes 31.9 and 22.6 ms once warm.

**The shipped command** hashes, reads metadata, classifies and groups the same 416 files in 1.44 s with 8 isolated workers. The bare Go engine with 8 threads takes 1.35 s, so isolation and the extra work together cost about 7%.

## Connecting Rust to Go

| Per call, median | Icon | WebP photo | 12 MP JPEG |
|---|---:|---:|---:|
| Go, in process | 0.06 ms | 33.2 ms | 147.7 ms |
| Go worker process | 0.16 ms | 33.5 ms | 148.0 ms |
| Rust, new process per file | 0.71 ms | 26.4 ms | 63.2 ms |
| Rust worker process | 0.11 ms | 23.1 ms | 61.4 ms |
| Rust library through cgo | 0.03 ms | 24.3 ms | 55.1 ms |

- **Overheads:** an empty round trip takes 29 µs to a Go worker and 58 µs to a Rust worker. An empty cgo call takes 22 ns. Starting and ending a process takes 1.5 ms for Go and 0.5 ms for Rust.
- **Small files:** a Rust worker is slower than in-process Go. Sending 100 icons per request cuts the cost from 113 to 36 µs each.
- **Copying pixels is a poor design.** Sending 12 MP of decoded pixels to a Rust worker takes 62 ms, against 43 ms to measure them in Go. Any worker should receive a path and decode for itself.

| | Rust worker | Rust through cgo |
|---|---|---|
| Crash or memory fault | contained, as with today's Go workers | ends the whole program |
| Go build | unchanged, no cgo | needs cgo and a C toolchain per target |
| Distribution | a second 3.7 MB binary per platform | one binary, harder cross-compilation |
| Memory ownership | none shared | manual rules at every call |
| Upkeep | two toolchains, two decoder sets, version matching | the same, plus an ABI |

The Rust build adds 51 crates and took over 2 minutes from cold. Go gained one module.

### Damaged input

Neither side crashed on 251 damaged or hostile files, and no Rust panic was seen. There were two differences:

- **Rust's JPEG decoder reported success for all 60 damaged JPEGs**, including files missing 90% of their data. Go returned an error for 58, which is what lets us report damage. A Rust version would need its own truncation check.
- **Rust refused a valid icon** containing an RGB PNG, which Go reads.

A Rust worker offers no new fault containment. The disposable Go workers already contain crashes, hangs and excess memory.

## Recommendation

**Continue with pure Go.**

- The gain is real: 1.9 to 2.4 times end to end, and 2.7 times on very large photos.
- The saving is small in use: about 1 ms per image at 16 threads, or 0.7 s for the 416-file folder at 8.
- The cost is permanent: a second toolchain, a second binary for each platform and a second set of decoders with different behaviour on damaged files.
- WebP, the format that motivated this work, decodes at nearly the same speed in both.

**Reopen the question if** any of these is measured in real use:

1. Image analysis takes more than a third of total run time once OCR or models are included.
2. Typical jobs exceed 100,000 images or consist mainly of photos above 24 MP.
3. HEIC or AVIF decoding becomes necessary and the best safe decoder is in Rust.

If that happens, use a persistent worker that receives paths in batches, not cgo. Before that, try cheaper Go changes: decode JPEGs at reduced size and speed up resizing, edges and text texture. None of these has been tried.

## Problems found on the way

- **WebP colours were wrong.** Go's WebP library returns a narrower brightness range than its image type implies, so black read as 16 and white as 235. The Rust comparison exposed it. It is fixed and tested.
- **M3.5 proposed `png-image-1024x1024` as an informative name.** It no longer does. Only the opt-in preview was affected.
- **Adding decoders changed existing behaviour.** Go registers decoders globally, so WebP support altered default recovery evidence until the older extractor was restricted to its original formats.

## Limitations

- One machine, under WSL2. Core types are hidden and clock speeds are not fixed, so scaling above 8 threads is specific to this setup.
- Two to five repetitions per batch result. The 10,000-image runs had two.
- 416 distinct files. No independent HEIC files and few real scans or screenshots.
- **Windows:** the Go tests for `imaging`, `naming` and `recovername` pass natively. In a 104-file sample, `images` output matched Linux exactly. One extractor test and 11 client tests fail when run outside the source tree, and fail the same way on the previous commit. Rust was **not** built or tested on Windows. macOS was only cross-compiled.
- Neither language used profile-guided optimisation, and Go's experimental `simd` package was not tried.

## Dependencies

| Component | Licence | Known advisories |
|---|---|---|
| `golang.org/x/image` 0.49.0 | BSD-3-Clause | none (`govulncheck`) |
| 56 locked Rust crates including build tools, benchmark only | all permissive: MIT, Apache-2.0, BSD, Zlib, 0BSD, Unlicense, Unicode-3.0 | none (OSV database) |

## M4b: plan

Target: i7-12700K, 64 GB of memory, GTX 1660 Ti. **Nothing in this section has been measured here.** Published figures come from other hardware.

| Step | Suggestion | Why | Check first |
|---|---|---|---|
| 1. OCR | Compare existing Tesseract support with PP-OCRv5 mobile | The likeliest source of real names. [Models total about 20 MiB](https://docs.rs/crate/oar-ocr/0.8.1/source/docs/models.md) | Upstream licence, accuracy on our files |
| 2. Zero-shot labels | A small CLIP-type model with a fixed label list | Covers photos without text, and also scenes and document types | [MobileCLIP2](https://github.com/apple/ml-mobileclip) copies carry [conflicting licence labels](https://huggingface.co/gerwain/MobileCLIP2-S2); find a clearly permissive model |
| 3. Object detection | D-FINE-N or RF-DETR Nano, only if step 2 falls short | [Listed as Apache-2.0](https://roboflow.com/blog/best-commercially-usable-object-detection-models), unlike AGPL YOLO models | Whether "dog, person" improves a filename at all |

**Runtime.** ONNX Runtime, in a separate long-lived worker process. The [Go binding](https://github.com/yalue/onnxruntime_go) needs cgo and a matching shared library, so keeping it in its own binary leaves the main program pure Go and contains native crashes. The measured round trip of 0.03 to 0.06 ms is negligible beside model inference.

**CPU first.** It works for every user and avoids distributing CUDA. Try the GPU only if CPU time is a real problem. The 1660 Ti's 6 GB should fit these small models, but current [CUDA 12 builds](https://onnxruntime.ai/docs/execution-providers/CUDA-ExecutionProvider.html) must be tested on it.

**Order of work:**

1. Label about 100 pictures, including the 40 WebP files, with what a good name would contain. This needs a person and should be agreed first.
2. Run OCR on files routed to `ocr` and on a random sample of the rest. This measures both OCR and routing.
3. Emit OCR text as inferred facts. Keep every image-only name in review.
4. Try zero-shot labels on files that still have no name. Allow "no label".
5. Report useful, generic and wrong names separately. Stop if wrong names outweigh useful ones.

Start with OCR. An unidentified picture is better than a misleading name.

## Reproduce

```sh
python3 evaluation/image/corpus.py fetch     # 61 MB, hash-checked
python3 -P evaluation/image/corpus.py build
sh evaluation/image/build.sh                 # about 2 GB of Rust build files
for s in environment stages codecs scaling large storage interop shipped damage; do
  python3 evaluation/image/bench.py $s > .m3-images/results/$s.json
done
python3 evaluation/image/collect.py > evaluation/results/m4a.json
python3 evaluation/image/quality.py .m3-images/bin/recovername > evaluation/results/m4a-quality.json
```

Run the timed sections one at a time on an idle machine. The corpus also uses the private M3a workspace for the 40 WebP files.
