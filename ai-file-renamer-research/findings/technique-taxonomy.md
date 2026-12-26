# Which techniques suit file naming

Deliverable 3. Numbers without a source label are measured here (`measurements.md`).

## The main distinction

Search, classification and summarising ask "what words matter in this document?". Naming asks "**what would its owner call it?**". Most documents already answer that somewhere: a title line, a subject, a caption, a case name. So the task is mostly **finding and choosing a phrase**, not scoring words.

The experiments bear this out. Methods that score words produce bags of keywords (5% to 24% good). Methods that choose an existing phrase do better (43% to 51%).

## Classical language methods

| Technique | Verdict for naming | Evidence | Use it for |
|---|---|---|---|
| Candidate title ranking with position, font and frequency features | **Adopt. The core method.** | 51% good here. Demonstrated by Hu et al. (2006) on Word and PowerPoint: precision 0.81 and 0.88, beating both largest-font and first-line rules, and holding up across domains and languages | Main naming method |
| Largest font and other structure rules | Adopt as a feature | 43% good. SciPlore Xtract scored 0.78 on 1,153 arXiv papers (demonstrated) | Ranker feature; good fallback |
| TF-IDF against the user's own files | Adopt as a feature | 17% alone | Measures how distinctive a phrase is, and finds repeated boilerplate |
| Document-frequency of whole lines | Adopt | Exposed nine files named after one template label | Rejecting letterheads and form labels |
| TextRank | Do not ship as a namer | 24% good, 17 ms. Gallina et al. (2020) found it below plain TF-IDF on all nine benchmarks (demonstrated) | Nothing the ranker lacks |
| YAKE | Do not ship as a namer | 20% good. LGPL/GPL terms | Possibly 1 or 2 qualifier words on plain text, where it scored 33% against the app's 28% |
| RAKE | Reject | 5% good; it favours long rare strings such as tables | |
| BM25 | Not a naming method | It ranks documents for a query | Search over the finished collection |
| Collocations and multiword terms | Useful in small doses | Not tested alone | Keep phrases whole when a name is cut to length |
| First phrases | Strong baseline, weak alone | 26% good | Position feature |
| Topic modelling | Reject | Not tested; topics are word lists and need many files | |
| Extractive summarising | Reject for names | A summary sentence is too long for a name | Evidence for an LLM prompt |
| Sentence and paragraph importance ranking | Use for context, not names | Not tested as such. TextRank on words did not help | Choosing which passages to send an LLM |
| Latent semantic similarity | Reject for ranking | No gain (50% against 51%) | Clustering, perhaps |
| Named entity recognition | Adopt narrowly, test first | Not tested. Most sample names needed an entity (company, case, place) | Filling slots for known document types |
| Dates by pattern | Adopt | Not tested alone | A name suffix, with its role checked (issued, due, printed) |
| Language detection | Adopt, cheap | Not tested | Choosing stop words and OCR language |
| Boilerplate detection | Adopt for HTML | Two shallow features reach about 92% F1 on news pages (demonstrated, Kohlschütter 2010) | HTML with no usable title |
| Layout analysis models | Defer | Not tested | Scans whose OCR text has no clear order |

### Overlooked work worth reading

1. **Hu, Li, Cao et al. (2006), title extraction from general documents.** The closest published match to this project. It measured exactly the failure the app has: file-property titles are right 26.5% of the time.
2. **SciPlore Xtract (2010).** One font-size rule, still competitive with trained tools of its day.
3. **Kohlschütter et al. (2010).** Two numbers per text block do most of the work.
4. **Digital-forensics fragment classification.** Relevant to damaged files and rarely cited in renaming tools.

## Is a name descriptive, or a pile of keywords?

Signals that separate them, for use as ranker features or rejection rules:

- **Contiguity.** The words appear in the document in that order, as one line or adjacent lines.
- **Distinctiveness.** At least one word is rare in the rest of the collection.
- **Recurrence.** The content words appear again later. It carries one of the largest weights in the ranker, although removing it alone changed little.
- **Not furniture.** The line is not an address, phone number, person list, form label or agency header.
- **Completeness.** It does not stop at a preposition, as in "statement of".

## Image techniques

| Technique | Verdict | Evidence | Needs a model? |
|---|---|---|---|
| OCR | **Adopt. Highest-value step for images** | Words in 41 of 113 images; a subject-naming caption in about 30 | Small, about 32 MB |
| Text-region detection | Comes with OCR | PP-OCR runs a detector first, 10 MB of the 32 | Yes. Its box count alone is a useful "has text" test |
| EXIF, IPTC, XMP | Adopt, expect little on stripped files | Capture date in 13%, useful description in none | No |
| Pixel statistics to tell photo from graphic | Adopt as a router | 84% accurate, under 50 ms with hashes in Python | No |
| Perceptual hash | Adopt for grouping | Exact copies at distance 0 to 4; false matches from 6 upward | No |
| Screenshot test (exact screen sizes, few colours, flat areas, window furniture) | Plausible, test | No screenshots in the sample | No |
| Document-image classifier | Defer | RVL-CDIP, the usual benchmark, has 8.1% label errors and at least 32% test overlap (demonstrated), so published accuracy is inflated | Yes |
| Zero-shot image embeddings (SigLIP 2, CLIP family) | Promising, unproven here | Labels from a fixed list, such as "beach" or "sheet music" | Yes, 0.4B parameters for SigLIP 2 base |
| Scene recognition (Places365) | Defer | About 55% top-1 on its own benchmark (demonstrated); a 2017 model | Yes |
| Object detection | Reject for names | "person, chair, cup" is a poor name | Yes |
| Colour histograms, edges, texture | Router features only | Say nothing about the subject | No |
| General vision-language model | Reserve | Not measured. SmolVLM 256M claims under 1 GB of GPU memory and warns that its output can be inaccurate | Yes |

### By image kind

| Kind | Local route | Honest name without a vision model |
|---|---|---|
| Screenshot | Size and colour rules, then OCR of the title bar or largest text | `screenshot-<app or heading>-<date>` |
| Scanned document | OCR, then the ordinary document ranker | Same as a digital document |
| Receipt | OCR, then merchant (top lines), total and date by pattern | `receipt-<merchant>-<date>` |
| Chart or diagram | OCR of title and axis labels | `<title>`, else `chart-<axis words>` |
| Poster, meme | OCR, largest text | `<largest phrase>` |
| Musical score | OCR of the heading, plus staff-line detection to recognise the kind | `score-<title>-<composer>` |
| Photograph | Date and place if they survive, then similarity groups | `photo-2009-07-14-01`, or `photo-group-07-03` |
| Artwork | Similarity groups | Needs a vision model or a person |

**What truly needs a vision-language model: photographs and artwork with no text and no metadata, when a date or group name is not enough.** In this sample that is most photographs.

## Specialised local models

| Model kind | Could it replace LLM calls? | Position |
|---|---|---|
| OCR (PP-OCR small, Tesseract) | Yes. Turns empty image prompts into text | Adopt |
| Logistic ranker | Yes. The largest measured gain, no runtime | Adopt |
| Document-type classifier | A little. Rules matched trained models on 120 files | Rules first; train when 1,000 or more labels exist |
| Small NER (GLiNER small, 166M parameters, 183 MB quantised) | Perhaps, for invoices, contracts and letters | Experiment |
| Static embeddings (potion-base-8M, 7.6M parameters) | Probably not for naming; useful for grouping | Experiment |
| Sentence transformers | Unlikely to beat the above enough to justify the runtime | Defer |
| Neural file typing (Magika, 3 MB) | Not on intact files; yes on files missing their header | Recovery mode only |

A small set, OCR plus the ranker plus rules, is likely to replace most of today's LLM calls, because most of those calls are caused by missing text. That last step is plausible, not measured end to end.
