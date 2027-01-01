# M8b.2d — Windows PDF previews

Since [M8e.2](m8e2.md) pages are drawn in software instead of by the graphics
card, which is faster, and contained mode also needs ReviewReader.exe beside
FileReview.exe. The steps to build are there.

Windows x64 now uses Windows.Data.Pdf. Build from desktop with VS 2022
Community (Desktop C++ workload and Windows SDK), run native\pdf\build.cmd
from that directory, then npm run build and
`go build -tags production -ldflags="-H windowsgui" -o FileReview.exe .`.
Keep ReviewPdf.exe beside FileReview.exe in a trusted directory. Both are
development outputs. Windows users need no Poppler installation for preview.
The CLI's optional scanned-page OCR component still checks for Poppler.
Other systems use the previous Poppler backend.

The SDK projection gives typed async calls with a static CRT, avoiding a Go
COM vtable implementation and a new runtime. Each page starts a fresh
preview worker. Its sibling helper opens a read stream, waits in an MTA,
renders one page and writes a little-endian uint32 count and Windows PNG.
The preview worker checks dimensions before decoding and encodes a new JPEG.
The original document never enters WebView2. Limits include 20 MiB PNG,
2,048 pixels per axis, the existing renderer job and preview deadline.
An extreme media box was silently clamped by Windows. Reject dimensions
outside 1..19,200 DIPs or aspect above 64 after Windows normalization.
This can exclude long banners and cannot detect every oversized source box.

Whole describes returned pixels only. Windows may repair damage silently.
Known damage still marks the result partial. A refusal leaves Show text
available, including existing marked fragments. No password prompt or retry.

## Evidence

On the Windows host, build the helper beside
`go test -c -o preview.test.exe ./internal/preview` and run
`preview.test.exe -test.run WindowsPDF -test.v` on a local drive.
The test skips without the helper. Synthetic Helvetica, grid and diagram
strokes, inline RGB scan, rotated and cropped, wide and tall three-page files passed page order
1/3/2, dimension and dark-pixel checks. Out-of-range, junk, truncated and
extreme-aspect inputs gave no image. A 1 ms deadline interrupted a request.
A qpdf AES-256 locked copy of the fixture survey with synthetic passwords
returned code 8. No embedded-font fidelity comparison or visual sign-off.
The launcher and worker still have user authority at this stage.

Fresh 300-pixel calls including worker close took 341–465 ms for observed
scan, grid and text samples under concurrent tests. Three separate helper
runs on the fixture survey at 1024 took 373/317/328 ms including launch
and polling. Sampled peak working sets were 45/52/53 MB and outputs
16,289/16,655/16,625 bytes. Each process exited before the next.
There is no warm document cache. Repeated starts cost more than the
previous prototype's in-process subsequent calls.

Linux Go suite, vet, module verification, engine/tools/preview race,
vision, desktop server tests, npm test/build, smoke and explore passed
(using cached Chromium 1248 via CHROME). Windows UI Automation on the
invisible desktop displayed the page. A first run detected my concurrent
benchmark and test binary writes in the fixture root. Repeat with the
M8b.2c -Previews command in a dedicated synthetic directory. A second run also detected creation of a GPU log directory by the driver. Keep executables outside the measured tree.
Manual assistive technology, keyboard, contrast and physical display
acceptance remain open.

The isolated rerun passed every preview and both unchanged-review checks.
The worker ended 51 ms after closing during a large image. Rotation with a
cropped 3:2 page passed the portrait check. The deadline covered a new
request and does not pinpoint cancellation inside the WinRT call.


M8e.1 adds a generated embedded-font case, a contained rendering comparison
and an abrupt-exit storage finding. See [the boundary results](m8e1.md).
