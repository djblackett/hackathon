# Annotated bibliography

Deliverable 12. I opened every page listed here on 2026-12-26, some as stored copies from earlier in 2026. "Abstract" means that I read only the abstract or landing page. Three sources that failed are listed at the end.

## Titles, keyphrases, boilerplate

- **Hu, Li, Cao, Teng, Meyerzon, Zheng (2006). Automatic extraction of titles from general documents using machine learning.** [Microsoft Research page](https://www.microsoft.com/en-us/research/?p=151939), [report text](https://www.slideshare.net/slideshow/tr200617doc-word-document/3858539). The closest precedent. File-property titles 26.5% right; learned extraction reaches 0.81 precision on Word and 0.875 on PowerPoint. The full text was read on a slide-sharing copy.
- **Lipinski, Yao, Breitinger, Beel, Gipp (2013). Evaluation of header metadata extraction approaches and tools for scientific PDF documents.** [PDF](https://gipplab.uni-goettingen.de/wp-content/papercite-data/pdf/lipinski13.pdf). 1,153 arXiv papers. Titles: GROBID 0.92, SciPlore Xtract 0.78.
- **Beel, Gipp, Shaker, Friedrich (2010). SciPlore Xtract.** [Record](https://bibtex.github.io/ECDL-2010-BeelGSF.html). Record only. Its results are taken from Lipinski et al.
- **Gallina, Boudin, Daille (2020). Large-scale evaluation of keyphrase extraction models.** [arXiv 2003.04628](https://ar5iv.labs.arxiv.org/html/2003.04628). Simple baselines still compete; TextRank trails TF-IDF on all nine datasets.
- **Mihalcea, Tarau (2004). TextRank.** [PDF](https://web.eecs.umich.edu/%7Emihalcea/papers/mihalcea.emnlp04.pdf). F 36.2 on Inspec abstracts, which are short and clean, unlike recovered files.
- **YAKE.** [PyPI](https://pypi.org/project/yake/). Unsupervised, no corpus needed. States both GPLv3 and LGPLv3.
- **Kohlschütter, Fankhauser, Nejdl (2010). Boilerplate detection using shallow text features.** [PDF](https://course.khoury.northeastern.edu/cs6200sp15/extra/07_du/Boilerplate%20Detection%20using%20Shallow%20Text%20Features.pdf). Word count and link density reach about 92% F1.

## File types, damage, corpora

- **Fratantonio et al. (2024). Magika.** [arXiv 2409.13768](https://arxiv.org/html/2409.13768v1), [repository](https://github.com/google/magika). 99% average F1 on balanced data; reads three 512-byte windows. Polyglots were not tested.
- **Mittal, Korus, Memon (2019). FiFTy.** [arXiv 1908.06148](https://ar5iv.labs.arxiv.org/html/1908.06148). 77.5% on 75 types, 55.9% on Govdocs. Shows how fragment results fall on new data.
- **Govdocs1.** [Digital Corpora](https://digitalcorpora.org/corpora/files/). Nearly a million .gov files found by random-word searches. Contains malware.
- **CC-MAIN-2021-31-PDF-UNTRUNCATED.** [Digital Corpora](https://digitalcorpora.org/cc-main-2021-31-pdf-untruncated/). 7.9 million PDFs with original URLs, which give natural file names.
- **Davies, Macfarlane, Buchanan (2022). NapierOne.** [arXiv 2201.08154](https://export.arxiv.org/abs/2201.08154), abstract; [AWS registry](https://registry.opendata.aws/napierone/). 44 types, over 500,000 files.
- **PhotoRec manual, after using PhotoRec.** [cgsecurity.org](https://cgsecurity.org/testdisk_doc/after_using_photorec.html). Names are lost; suggests ExifTool, sorting and removing duplicates.

## Confidence, cascades, judges

- **Guo, Pleiss, Sun, Weinberger (2017). On calibration of modern neural networks.** [arXiv 1706.04599](https://ar5iv.labs.arxiv.org/html/1706.04599). Defines expected calibration error; one- and two-parameter fixes work well.
- **Geifman, El-Yaniv (2017). Selective classification for deep neural networks.** [arXiv 1705.08500](https://arxiv.org/abs/1705.08500), abstract. The accept-or-abstain framing.
- **Angelopoulos, Bates. A gentle introduction to conformal prediction.** [arXiv 2107.07511](https://arxiv.org/abs/2107.07511), abstract. Error guarantees without assumptions on the model.
- **Chen, Zaharia, Zou (2023). FrugalGPT.** [arXiv 2305.05176](https://arxiv.org/abs/2305.05176), abstract. Cascades match the best model at up to 98% lower cost, on question answering.
- **Xiong et al. (2024). Can LLMs express their uncertainty?** [arXiv 2306.13063](https://arxiv.org/abs/2306.13063), abstract. Stated confidence tends to be too high.
- **Zheng et al. (2023). Judging LLM-as-a-judge.** [arXiv 2306.05685](https://arxiv.org/abs/2306.05685), abstract. Over 80% agreement with people, with position, length and self-preference bias.
- **Same text, different filename: are LLM judges biased? (2026).** [arXiv 2611.01829](https://arxiv.org/pdf/2611.01829). Filenames shift scores by 0.1 to 0.2 of 10 on average, more on single documents. Only four human documents.
- **A survey on active feature acquisition strategies (2025).** [arXiv 2502.11067](https://arxiv.org/html/2502.11067v2). When to buy more evidence. Greedy choices are often strong.

## Similarity and images

- **Manku, Jain, Das Sarma (2007). Detecting near-duplicates for web crawling.** [PDF](https://www.www2007.cpsc.ucalgary.ca/papers/paper215.pdf). SimHash, 64 bits, distance 3: about 0.75 precision and recall.
- **Larson, Lim, Leach (2023). On evaluation of document classification with RVL-CDIP.** [arXiv 2306.12550](https://arxiv.org/html/2306.12550v1). 8.1% label errors, at least 32% overlap.
- **Places365.** [Repository](https://github.com/CSAILVision/places365). About 55% top-1. Models CC BY.
- **SigLIP 2 base.** [Model card](https://huggingface.co/google/siglip2-base-patch16-224). Apache-2.0, 0.4B parameters.
- **MobileCLIP2 S0.** [Model card](https://huggingface.co/timm/MobileCLIP2-S0-OpenCLIP/blob/main/README.md). Small and fast; Apple's own licence.
- **SmolVLM 256M.** [Model card](https://huggingface.co/HuggingFaceTB/SmolVLM-256M-Instruct). Under 1 GB GPU memory claimed; warns of plausible but wrong output.

## Libraries and official documentation

- **go-pdfium.** [Repository](https://github.com/klippa-app/go-pdfium). Three modes and their trade-offs, including the sandboxed one.
- **ledongthuc/pdf.** [Go package page](https://pkg.go.dev/github.com/ledongthuc/pdf). Lists its own limits, and newer styled-text functions.
- **mimetype.** [Go package page](https://pkg.go.dev/github.com/gabriel-vasile/mimetype). MIT.
- **mscfb.** [Go package page](https://pkg.go.dev/github.com/richardlehane/mscfb@v1.0.5). Compound-file reader, Apache-2.0.
- **onnxruntime_go.** [Repository](https://github.com/yalue/onnxruntime_go). Needs cgo and a matching runtime library.
- **magika-go.** [Go package page](https://pkg.go.dev/github.com/robherley/magika-go). Third-party; needs ONNX Runtime and cgo.
- **RapidOCR.** [Repository](https://github.com/RapidAI/RapidOCR). Apache-2.0 for code and models.
- **PP-OCR model sizes, oar-ocr.** [docs.rs](https://docs.rs/crate/oar-ocr/0.8.1/source/docs/models.md). A Rust OCR crate with a clear size table.
- **Tesseract.** [README](https://github.com/tesseract-ocr/tesseract/blob/main/README.md). Apache-2.0, over 100 languages.
- **lingua-go.** [Go package page](https://pkg.go.dev/github.com/pemistahl/lingua-go). 75 languages; last release 2023.
- **GLiNER small v2.1.** [Model card](https://huggingface.co/urchade/gliner_small-v2.1), [ONNX files](https://huggingface.co/onnx-community/gliner_small-v2.1/tree/main/onnx). 166M parameters, 183 MB as int8.
- **potion-base-8M and Model2Vec.** [Model card](https://huggingface.co/minishlab/potion-base-8M), [repository](https://github.com/MinishLab/model2vec). MIT. 92% of MiniLM's benchmark score.
- **GROBID.** [README](https://raw.githubusercontent.com/grobidOrg/grobid/master/Readme.md). Apache-2.0; about 10.6 PDFs a second on 16 processors, one reported run.
- **Xberg, formerly Kreuzberg.** [README](https://github.com/kreuzberg-dev/kreuzberg/blob/main/README.md), [Go package page](https://pkg.go.dev/github.com/xberg-io/xberg/packages/go). MIT Rust core with a static library for Go.
- **ExifTool.** [exiftool.org](https://exiftool.org/). Version 13.71, 23 December 2026.
- **Apache Tika.** [Home](https://tika.apache.org), [formats](https://tika.apache.org/3.2.2/formats.html). 4.3.0 and 3.4.0 are current.
- **MuPDF licence.** [Documentation](https://mupdf.readthedocs.io/en/1.27.0/license.html). AGPL or commercial.
- **go-landlock.** [Go package page](https://pkg.go.dev/github.com/landlock-lsm/go-landlock/landlock); **Landlock.** [Kernel documentation](https://www.kernel.org/doc/html/latest/userspace-api/landlock.html). What can be blocked, by kernel version.
- **OpenAI deprecations.** [Page](https://developers.openai.com/api/docs/deprecations). Shutdown dates for the app's models.

## Security and practice

- **OWASP LLM01:2026 Prompt injection.** [Page](https://genai.owasp.org/llm2026/llm012026-prompt-injection/). States that no reliable prevention exists.
- **CVE-2025-66516 in Apache Tika.** [Picus Security](https://www.picussecurity.com/resource/blog/apache-tika-xxe-vulnerability-cve-2025-66516-explained). A vendor's write-up. tika-core 1.13 to 3.2.1.
- **Presidio FAQ.** [Page](https://microsoft.github.io/presidio/faq/). No guarantee that all personal data is found.
- **Harvard Medical School, file naming conventions.** [Page](https://datamanagement.hms.harvard.edu/collect/file-naming-conventions). 40 to 50 characters, important parts first.

## Existing tools

- **LlamaFS.** [Repository](https://github.com/iyaja/llama-fs). **ai-renamer**, a fork. [README](https://unpkg.com/@rajrajhans/ai-renamer@1.0.29/readme.md). **Local File Organizer.** [Mirror](https://sourceforge.net/mirror/local-file-organizer/).
- **paperless-ngx, matching.** [Documentation](https://docs.paperless-ngx.com/matching/). A local network trained on the user's own choices.

## Tried and not read

- NapierOne's accepted manuscript: page not found.
- The lingua-go repository: fetch limit, so its Go package page was used.
- ExifTool's licence section: the page was cut short. Confirm it before bundling.
