# Existing tools and research

Covers research area 12.

## Automatic renaming with AI

| Tool | Approach | What it lacks for recovery |
|---|---|---|
| ai-renamer (a maintained fork read) | Sends each file to Ollama, LM Studio or OpenAI; adds EXIF and video location | No non-LLM route, no confidence |
| LlamaFS | Llama 3 through Groq, or local Ollama; Moondream for images, Whisper for audio; learns from moves in watch mode. MIT | An LLM for everything |
| Local File Organizer | Local language and vision models; preview mode. MIT | An LLM for everything |

I found no open-source renamer that ranks extracted evidence first and treats the LLM as an exception. That is this project's difference, and it is worth protecting. It rests on a short search, not a survey.

## Neighbouring tools

- **paperless-ngx.** Learns tags, correspondents and document types from the user's own files, with a small local neural network and no LLM. The best proof that a little user labelling goes far. Its documentation says that it needs a reasonable number of examples and labels that show in the text.
- **PhotoRec.** Its manual says that recovered files lose their names, and suggests sorting by extension, renaming with ExifTool and removing duplicates. **This is the workflow to beat.**
- **GROBID.** Solves academic headers well.
- **Apache Tika.** Solves broad extraction. Naming is left to you.

## Research

| Problem | State |
|---|---|
| Type detection for intact files | **Solved in practice.** 97% here with libmagic; Magika reports about 99% F1 (claimed, on balanced data) |
| Text from intact PDFs and Office files | **Solved** by PDFium and Tika |
| OCR of clear printed text | **Solved** |
| Near-duplicate documents and images | **Solved** by MinHash, SimHash and perceptual hashes |
| Titles of academic papers | **Mostly solved** |
| Titles of general documents | **Partly solved.** 0.81 to 0.88 precision (demonstrated); 51% under the stricter test here |
| Fragment classification | **Hard.** FiFTy reached 77.5% on its own 75 types and 55.9% on Govdocs (demonstrated) |
| Naming untitled spreadsheets and data | **Unsolved** |
| Naming photographs without metadata | **Unsolved without a vision model** |
| Knowing when a name is good enough | **Unsolved.** No threshold here reached 90% |

I found no public benchmark for filename quality. A good one would be a contribution in itself.
