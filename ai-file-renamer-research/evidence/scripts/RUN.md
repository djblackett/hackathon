# Running the experiments

Use a throwaway container without anything private in it. The corpus is untrusted and can contain malware. Never open its files with their native applications.

1. Clone the app to `/root/work/repo` and build it to `/root/work/bin/renamer` (`go build -o ... ./cmd/client`).
2. Download govdocs1 `000.zip` and `001.zip` from Digital Corpora (link in `findings/bibliography.md`) and unpack to `/root/work/corpus/g000` and `g001`.
3. `python3 -m venv /root/work/venv`, then install: magika yake pymupdf pypdfium2 rapidocr onnxruntime pillow imagehash scikit-learn olefile datasketch python-magic puremagic. `pdftotext`, `soffice` and `ffprobe` must be on the path.
4. Convert the slice's `.doc` files to text in `/root/work/lo` with `soffice --headless --convert-to txt:Text`.
5. Create `/root/work/res/ext`, `res/noext`, `res1/noext`, and `/root/work/labels/refs.tsv` (columns 4 to 7 of `labels-and-names.tsv`, joined with `|`, preceded by the row number).

| Order | Script | Answers |
|---:|---|---|
| 1 | `bugs.sh` | How the app behaves on awkward input |
| 2 | `mkviews.py`, `explain1.sh`, `parse.py` | Coverage per file type |
| 3 | `extract.py`, `legacy.py` | Text and titles from PDFs and old Office files |
| 4 | `sample.py` | Which 120 files are labelled |
| 5 | `methods.py`, `ranker.py`, `lsa.py` | Which naming method is best |
| 6 | `project.py`, `rep1.py` | Where today's LLM calls come from |
| 7 | `detect.py` | File type detectors and near duplicates |
| 8 | `damage.py`, `pdfstreams.py` | What survives damage |
| 9 | `images.py` | OCR, metadata, hashes |
| 10 | `xlang_*` | Go, Rust and the cost of crossing |

`legacy.py` ends with an error after saving its results, when it prints a sample from fewer than 22 spreadsheets. The results are complete.

These are experiment scripts, not production code.
