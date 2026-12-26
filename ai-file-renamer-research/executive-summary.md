# Executive summary

Deliverable 1.

## The answer

**Documents: about half can be named well with no LLM and no model file today, and probably well over half with more work. Photographs with no text and no metadata: only by date or group, not by subject.**

On 116 real documents, a small ranker with no model file gave good names to **51%**. The current app gave 23%. A good name is already written somewhere in **88%** of them, so most of the remaining gap is about choosing better, not about generating text.

What stays out of reach of local rules:

- untitled spreadsheets and raw data;
- photographs and artwork without text or dates;
- documents whose subject is never stated in one line. Together with the spreadsheets, that was about 12% here.

## What would change your plan

1. **LLM use is not the app's main problem. Wrong names it is sure of are.** Of names it accepted at its 0.75 threshold, 45% were good. The score reflects where a line came from, not what it says.

2. **It cannot yet finish a recovery run.** On 980 real files it stopped after two and wrote no report. A quarter to a third of files are never mentioned.

3. **`--rename` can destroy files.** Three files with one heading became one. Avoid that flag until it is fixed. Copy mode is safe.

4. **60% to 69% of today's LLM calls are avoidable in principle.** They are images described only as `png image 8x8`, or PDFs whose text the current library lost.

5. **The default cloud model is gone.** OpenAI lists `gpt-3.5-turbo` as shut down since 23 October 2026.

6. **Embedded titles are wrong about half the time.** 47% here; a Microsoft study found only 26.5% right.

7. **Keyword methods do not make names.** RAKE 5%, TF-IDF 17%, YAKE 20%, TextRank 24%. Picking a whole title line is the method that works.

8. **Rust is not justified.** The same routine ran equally fast in both languages. A better PDF library matters far more.

## Low-hanging fruit

None of these needs a model, a server or a second language.

| Change | Effect seen here |
|---|---|
| Refuse to call an LLM without real words | 163 of 477 calls removed |
| Use PDFium for PDFs | Readable text from 99%, where the app names 52% |
| Read titles from legacy Office files; fix the Tika gate | 259 files of 980 become readable |
| Use a signature library | Type accuracy 61%, against 97% for libmagic |
| Rank candidate titles | Good names 23% to 51% |
| Check embedded titles against the page | Rejects the 47% that mislead |
| Lower the score of first lines | The 0.75 to 0.83 band is 19% good |

## What to be careful about

- The labels were written by an LLM, me, on 2009 US government files. Treat 51% as a pilot. The comparison between methods is safer than the number.
- No confidence threshold reached 90% good. Keep review and copy as the default.
- **No LLM was tested.** There was no GPU, Ollama or API here. How much an LLM adds on top is the most important open question, and the roadmap tests it at M5.

## Where to go next

`decisions/roadmap.md`, milestone M0.
