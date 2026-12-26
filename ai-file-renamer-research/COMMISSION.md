<!-- Dave's commission, copied word for word from his main channel, 2026-12-26 20:03 UTC. He prefaced it with: "Put this research into its own channel" -->

# Deep Research: Local-First File Intelligence and LLM-Minimal Content Understanding

## Project context

I am developing an open-source application called AI File Renamer:

https://github.com/djblackett/hackathon

The application is written in Go and originated from a practical problem: recovering thousands of files from a corrupted filesystem where original filenames, directory structures and filesystem metadata had been lost.

The application has evolved into a content-aware file renaming system with:

- Modular file extractors.
- Content-based file type detection.
- Local evidence extraction and ranking.
- Deterministic filename generation.
- Confidence-based LLM fallback.
- OpenAI, Ollama and remote server backends.
- Apache Tika integration.
- Optional ExifTool and FFprobe integration.
- Non-destructive copying, review reports and automated tests.

Inspect the current repository before making recommendations. Do not propose existing functionality as though it has not been implemented.

## Primary research question

**How far can we develop automated file identification, content understanding and meaningful filename generation without relying on large language models?**

I want to minimize LLM usage, not eliminate it dogmatically. LLMs should be reserved for situations where they provide meaningful additional value and other approaches have proven insufficient.

There are several motivations:

1. Cloud LLM usage creates potential privacy concerns when analyzing sensitive files.
2. Local LLM inference can be computationally expensive and slow, even with GPU acceleration.
3. Processing thousands of recovered files through an LLM is potentially inefficient.
4. Many files contain sufficient evidence for useful naming without generative AI.
5. Specialized algorithms and smaller machine-learning models may solve narrowly defined problems more effectively than general-purpose LLMs.

Investigate an architecture in which analytical sophistication and computational cost increase progressively according to need.

## 1. Classical natural language processing and information retrieval

Conduct a substantial investigation of approaches to document understanding that predate or operate independently of modern LLMs.

Consider, but do not limit the research to:

- TF-IDF.
- BM25.
- TextRank and related graph-ranking methods.
- RAKE.
- YAKE.
- Statistical keyphrase extraction.
- Collocation and multiword expression extraction.
- Named entity recognition.
- Topic modelling.
- Extractive summarization.
- Document classification.
- Language detection.
- Sentence and paragraph importance ranking.
- Boilerplate detection.
- Document structure and layout analysis.
- Lightweight word and sentence embeddings.

Determine which methods are actually suitable for generating concise, informative filenames.

Do not assume that techniques effective for search, classification or summarization will necessarily be effective for file naming.

Investigate how multiple techniques could be combined to identify:

- Document subject.
- Document type.
- Important entities.
- Relevant dates.
- Projects and organizations.
- Meaningful multiword phrases.
- Distinguishing characteristics relative to similar documents.

Identify algorithms and research that may have been overlooked because contemporary software development increasingly defaults to LLM-based solutions.

## 2. Deterministic document intelligence

Investigate whether specialized analysis pipelines can recognize and meaningfully name common document categories without generative AI.

Examples include:

- Invoices and receipts.
- Academic articles.
- Books and e-books.
- Meeting minutes.
- Contracts.
- Bank statements.
- Insurance documents.
- Educational worksheets.
- Sheet music.
- Presentation slides.
- Software documentation.
- Source code.
- Configuration files.
- Logs.
- Spreadsheets and datasets.
- Email messages.

For each category, identify useful content signals, applicable algorithms, expected limitations and potential filename-generation strategies.

Investigate whether document classification should precede more specialized evidence extraction.

Examine how to distinguish a genuinely descriptive filename from a mechanically generated collection of keywords.

## 3. File recovery without reliable filesystem metadata

The original recovery scenario must remain central to the research.

Assume that:

- Original filenames may be missing or random.
- Directory paths may be meaningless.
- Filesystem creation and modification dates may be unreliable.
- File extensions may be missing or incorrect.
- Some files may be partially corrupted.
- Embedded metadata may survive, but cannot be assumed to exist or be accurate.

Investigate:

- File signature recognition.
- Content-based MIME and format identification.
- Container format inspection.
- Partial file parsing.
- Recovery of readable text from damaged files.
- Extraction of surviving embedded metadata.
- Identification of malformed or truncated files.
- Safe handling of untrusted binary content.
- Detection of misleading or generic embedded metadata.

Distinguish the work of reconstructing useful information from already recovered files from the separate problem of low-level disk recovery.

Recommend how external metadata, embedded metadata and content-derived evidence should be weighted in normal organization mode versus recovery mode.

## 4. Image intelligence without general-purpose vision LLMs

Investigate how useful information can be extracted from images using conventional computer vision and specialized local models.

Consider:

- Optical character recognition.
- Text-region detection.
- Image classification.
- Scene recognition.
- Object detection.
- Screenshot recognition.
- Document image classification.
- Layout analysis.
- Perceptual hashing.
- Near-duplicate detection.
- Image similarity.
- Image embeddings.
- Colour histograms.
- Edge and texture analysis.
- EXIF, IPTC and XMP extraction.

Investigate practical approaches to identifying and naming:

- Screenshots.
- Scanned documents.
- Receipts.
- Photographs.
- Diagrams.
- Charts.
- Musical scores.
- Artwork.
- Posters.
- Memes.
- Software interface captures.

Pay particular attention to cases where embedded metadata is absent.

Determine which operations can be implemented deterministically, which benefit from specialized small models, and which genuinely require a general-purpose vision-language model.

## 5. Specialized local machine learning

Research the middle ground between deterministic rules and general-purpose LLM inference.

Investigate whether small, specialized models can provide significant improvements in file understanding while remaining substantially cheaper and faster than local generative models.

Potential approaches include:

- Lightweight text classifiers.
- Named entity recognition models.
- Sentence transformers.
- Document classification models.
- OCR models.
- Small computer vision models.
- Image embedding models.
- Multilingual models.
- CPU-optimized and quantized inference.
- ONNX-compatible models and runtimes.

For promising models and libraries, investigate:

- Download size.
- Memory requirements.
- Cold-start time.
- CPU inference performance.
- GPU inference performance.
- Batch processing capabilities.
- Licensing.
- Cross-platform compatibility.
- Go and Rust interoperability.
- Whether models can operate completely offline.
- Maintenance and deployment complexity.

Evaluate whether a small combination of specialized models could replace a substantial proportion of existing LLM calls.

## 6. Evidence fusion and confidence estimation

The current application ranks evidence sources and applies heuristic confidence scores.

Investigate more sophisticated approaches to combining evidence from multiple independent or partially dependent sources.

Consider:

- Weighted evidence fusion.
- Probabilistic inference.
- Confidence calibration.
- Learning-to-rank methods.
- Contradiction detection.
- Corroboration between evidence sources.
- Rules for resolving conflicting metadata.
- Document-type-specific confidence models.
- Out-of-distribution detection.
- Abstention when evidence is insufficient.

Develop a principled framework for deciding whether to:

1. Accept a deterministic filename.
2. Perform additional local analysis.
3. Invoke a specialized local model.
4. Escalate to an LLM.
5. Leave the file unidentified or request human review.

Investigate whether the system can distinguish uncertainty concerning file type, document subject and filename suitability instead of collapsing all uncertainty into a single confidence score.

## 7. Adaptive analysis and computational budgeting

Design an analysis strategy that minimizes unnecessary work rather than indiscriminately applying every available algorithm to every file.

Investigate a possible cascade:

1. Cheap file identification.
2. Embedded metadata extraction.
3. Structural analysis.
4. Deterministic content analysis.
5. Specialized document or image analysis.
6. Small local machine-learning models.
7. Local or cloud LLM inference.
8. Human review.

However, do not assume that this exact ordering is optimal. Different file categories may warrant different analysis paths.

Investigate:

- Early stopping.
- Confidence-based escalation.
- Adaptive computational budgets.
- Cost-aware inference routing.
- Caching extracted evidence.
- Content-hash-based caching.
- Reusing results for duplicate files.
- Batch inference.
- Parallel extraction.
- Persistent inference workers.
- GPU utilization.
- Model loading and unloading.

Determine whether the application can dynamically select the next most informative operation based on the evidence already obtained.

## 8. Collection-level intelligence

Most file renaming systems analyze files independently.

Investigate whether analyzing a collection of recovered files collectively could improve individual filenames while reducing LLM dependence.

Consider:

- Exact duplicates.
- Near duplicates.
- Document version detection.
- Image similarity clusters.
- Related files belonging to the same project.
- Repeated templates.
- Shared document structures.
- Common organizations and entities.
- Corpus-specific vocabulary.
- Recurring boilerplate.
- Cross-document evidence propagation.

For example, could one well-identified document provide evidence that helps classify dozens of related documents?

Investigate the risk of propagating incorrect evidence through a collection and recommend safeguards.

## 9. Privacy and security architecture

Privacy is a primary motivation for minimizing LLM usage.

Investigate how the application could provide explicit and enforceable privacy profiles, such as:

- Deterministic analysis only.
- Local analysis and specialized local models.
- Local LLM fallback permitted.
- Cloud LLM fallback permitted.
- Selective escalation with user approval.

Examine:

- Network isolation.
- Sensitive information detection.
- Evidence minimization.
- Data redaction.
- Risks associated with logs, caches and analysis reports.
- Local model and dependency supply-chain security.
- Safe processing of malicious or malformed files.
- Archive decompression and resource limits.
- Parser crash isolation.
- Prompt injection embedded within documents.
- Preventing unexpected network access by local analysis components.

Do not assume that local inference automatically guarantees privacy or security.

Recommend a design that makes it straightforward for users to understand and control whether any file contents leave their machine.

## 10. Go versus Rust and specialized processing engines

The main application is written in Go, and there is no intention to rewrite it wholesale.

Investigate whether computationally intensive image analysis, document processing or other narrowly scoped operations would benefit from a specialized Rust component.

Compare:

- Pure Go implementations.
- Rust subprocess workers.
- Persistent Rust worker processes.
- Rust libraries integrated through cgo and a C ABI.
- WebAssembly-based extensions.
- Calling existing native libraries from either language.

Distinguish genuine language-level performance advantages from advantages caused by differences in library quality, algorithms and hardware acceleration.

Design a controlled benchmark using equivalent inputs, algorithms, concurrency limits and output-quality requirements.

Measure:

- End-to-end execution time.
- Files processed per second.
- Peak memory.
- CPU utilization.
- GPU utilization where applicable.
- Startup overhead.
- Cross-language communication overhead.
- Robustness against malformed inputs.
- Packaging complexity.

Recommend Rust only where the evidence supports its introduction.

## 11. Evaluation methodology

Develop a rigorous methodology for measuring whether the system is improving.

The central metric must not simply be the percentage of files that avoid LLM calls. A system that confidently generates bad filenames is not successful.

Propose a reproducible benchmark corpus containing:

- Diverse document formats.
- Well-structured and poorly structured documents.
- Images with and without text.
- Metadata-rich and metadata-stripped files.
- Incorrect and missing extensions.
- Randomly assigned filenames.
- Multilingual content.
- Duplicate and related files.
- Partially damaged files.
- Ambiguous or genuinely unidentifiable files.

Investigate publicly available, appropriately licensed datasets that could support this evaluation.

Develop metrics for:

- Correct file type identification.
- Filename informativeness.
- Filename accuracy.
- False confidence.
- Unnecessary LLM escalation.
- Abstention quality.
- Naming consistency.
- Privacy leakage.
- Throughput.
- Memory consumption.
- Computational and financial cost.

Propose a methodology for comparing:

1. The current implementation.
2. Improved deterministic analysis.
3. Deterministic analysis plus specialized local models.
4. A local LLM baseline.
5. A cloud LLM baseline.
6. Hybrid adaptive approaches.

Distinguish automated evaluation from human judgement. Do not rely exclusively on LLM judges to evaluate generated filenames.

## 12. Competitive and academic landscape

Investigate existing software, academic research and open-source projects related to:

- Automated file renaming.
- Intelligent document organization.
- Digital forensics and recovered-file classification.
- Document understanding.
- Local document management systems.
- Classical information retrieval.
- Automated metadata reconstruction.
- Intelligent photo organization.

Determine which problems are already well solved and which remain difficult.

Identify reusable libraries and research rather than recommending that every algorithm be implemented from scratch.

## Required deliverables

Produce:

1. An executive summary of the most important findings.
2. An evidence-based assessment of the current repository.
3. A comparative taxonomy of promising analysis techniques.
4. A ranked inventory of relevant libraries and models, including licensing and operational constraints.
5. A proposed adaptive local-first analysis architecture.
6. A principled confidence and escalation framework.
7. A recovery-specific analysis strategy.
8. A reproducible evaluation and benchmarking methodology.
9. A Go/Rust interoperability experiment specification.
10. A prioritized implementation roadmap with dependencies, milestone boundaries and measurable acceptance criteria.
11. A list of promising but unproven research directions requiring experiments.
12. An annotated bibliography containing primary research papers, official documentation and relevant open-source implementations.

For each major recommendation, identify:

- Supporting evidence.
- Expected benefit.
- Implementation difficulty.
- Computational cost.
- Privacy implications.
- Dependencies.
- Important uncertainties.
- How the recommendation could be experimentally validated.

Explicitly identify low-hanging fruit that could substantially reduce LLM calls without introducing heavyweight dependencies.

Provide the research in a structured Markdown package suitable for subsequent use by Codex and Claude Code.

Do not modify the repository. Keep research findings separate from proposed implementation decisions.

## Research standards

Be critical, empirical and willing to challenge the project's existing assumptions.

Do not recommend a technique simply because it is fashionable, academically interesting or theoretically powerful. Establish whether it is appropriate for practical, high-volume file naming.

Distinguish demonstrated performance from vendor claims, plausible hypotheses and speculation.

The ultimate objective is not to eliminate LLMs entirely. It is to develop an intelligent file-analysis system that understands when they are genuinely necessary.
