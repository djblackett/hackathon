# Go and Rust: experiment specification

Deliverable 9.

## Position

**Do not add Rust now.** The evidence points elsewhere:

| Fact | Label |
|---|---|
| The same text routine ran at 51 MB/s in Go and 52 to 55 MB/s in Rust | Measured, one routine |
| A better **library** moved PDFs with usable text from about half to 99%, regardless of language | Measured |
| The slow steps (PDF, OCR, models) are already C++ libraries in either language | Fact |
| The app's bottleneck is a single extraction goroutine and files over 20 s, not computation | Measured |
| PDFium in WebAssembly gives crash isolation from Go without cgo | Claimed by its author, not run |

Rust would be justified by **a library that Go lacks**, or by **crash isolation**, not by speed.

## Crossing the boundary

| Method | Cost measured here | Isolation | Packaging |
|---|---|---|---|
| Pure Go | None | Go panics can be recovered; hangs need a timeout | Best: one binary, every platform |
| Static library through cgo | 46 ns per call | None: a crash ends the app | C toolchain per platform; loses the cgo-free build |
| Running worker over pipes | 27 µs small, 50 µs for 64 KiB, 0.5 ms for 1 MiB | Good | One extra binary |
| New process per file | 1.5 ms, or 52 ms for FFprobe | Best | One extra binary |
| gRPC | Not measured | Good | More code; no gain over pipes on one machine |
| Native C or C++ library from either language | About the same through cgo or Rust's FFI (plausible) | None without a separate process | Same shared libraries to ship either way, so no reason to add Rust |
| WebAssembly inside Go | Not measured; about 2 times slower than native claimed for PDFium | Good, memory-safe sandbox | Best: one Go binary |

A PDF takes about 7 ms, so 50 µs is under 1%. **Communication cost should not drive the choice.** Prefer WebAssembly, then a running worker.

## Question

For the same library and the same output, does moving a component to Rust improve speed, memory or crash safety enough to pay for a second toolchain?

## Three experiments

**E1. Language alone.** The same algorithms written plainly in both, by the same person, standard libraries plus one agreed hash map: tokenise and count; MinHash with 128 permutations; candidate features and ranking; ZIP local-header salvage. No SIMD in one and not the other.

**E2. Library alone.** The same C or C++ library behind both: PDFium through `go-pdfium` and through a Rust binding; ONNX Runtime through `yalue/onnxruntime_go` and through a Rust binding. Any difference is the wrapper.

**E3. Whole component.** Current Go extractors, Go with Tier 1 libraries, and Xberg (Rust) through its Go binding, on the same 1,000 files.

## Control

- Same files in the same order, page cache warmed, then a cold run reported separately.
- 1, 2, 4 and 8 workers. Pin threads inside the libraries to 1.
- Same limits on pages, text and time.
- **Equal quality**: normalise whitespace and compare text; a run counts only if 98% of files match, or differences are listed.
- Release builds, versions and flags recorded. Ten repetitions; report median and spread.
- Linux first, then Windows and macOS for packaging.

## Measures

| Measure | How |
|---|---|
| End-to-end time, files per second | Wall clock around the batch |
| Peak memory | Resident size summed over child processes |
| Processor use | User plus system time over wall time times cores |
| GPU use | `nvidia-smi` sampled each second; OCR and embeddings only |
| Startup | First result from a cold process, ten times |
| Boundary cost | Same call with an empty body, 0 bytes to 1 MiB |
| Malformed input | Crashes, hangs and missing results over 500 damaged files plus one hour of fuzzing |
| Packaging | Build steps, binary size, platforms built in CI, clean-machine install |

## Decision rule, fixed before running

Adopt Rust for a component only if **one** holds and the user still installs a single download on all three systems:

1. At least 2 times faster **end to end** on the 1,000 files, not on a kernel.
2. At least half the peak memory, where memory limits the batch.
3. Handles a format class, or survives malformed files, that no Go option does.

Otherwise stay with Go. My expectation, which is only plausible: E1 differs by under 30%, E2 by under 10%, and E3 turns on format coverage.

## Pilot code

`evidence/scripts/xlang_*`: worker, static library and Go driver. The Go `import "C"` line links `librsx.a`, built with `rustc --crate-type staticlib`.
