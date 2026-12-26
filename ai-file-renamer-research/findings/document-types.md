# Naming strategies by document type

Covers research area 2. Signals and limits are my design reasoning unless marked measured or demonstrated.

## Should classification come first?

**Only a rough one.** Three stages work best:

1. Container type (PDF, OOXML, email). This decides which parser runs.
2. A cheap family guess: slides, data, mail, legal, page, prose. Eight rules reached 62% here (optimistic).
3. Run the general ranker anyway, and let the family add templates and weights.

Hard classification first is risky, because a wrong class picks the wrong extractor and everything after it fails. So keep the general candidate in the race and let the specialised one win only when its required fields are present.

## Categories

| Type | Signals | Method | Name pattern | Limits |
|---|---|---|---|---|
| Invoice, receipt | "invoice", "total", currency, tax number, a table ending in a sum | Field patterns near labels; merchant from the top lines | `invoice-<vendor>-<number>-<date>` | Vendor is often a logo image; several dates |
| Academic article | "abstract", "references", author line, DOI, two columns | Largest font on page 1; DOI or arXiv id by pattern; GROBID if many | `<first-author>-<year>-<short title>` | Banner text can win; year may be a preprint's |
| Book, e-book | EPUB package metadata, ISBN, table of contents | EPUB title and creator, checked against the first pages | `<author>-<title>` | Converted files carry the tool's name as title |
| Meeting minutes | "minutes", "present", "apologies", "agenda", motions | Group name from the heading, plus the meeting date | `minutes-<group>-<date>` | Draft and final look alike |
| Contract | "agreement", "between", "party", signature block | Title line plus the two names after "between" | `<agreement type>-<party a>-<party b>-<date>` | Templates have blanks instead of names |
| Bank statement | Bank name, "statement period", running balance | Institution, period end. **Never the account number** | `statement-<bank>-<yyyy-mm>` | Sensitive; keep local |
| Insurance | "policy", "insured", "premium", "claim" | Insurer, policy kind, period | `insurance-<insurer>-<kind>-<year>` | Policy numbers are sensitive |
| Worksheet | "name: ____", numbered questions, "grade" | Topic line; most distinctive terms in the questions | `worksheet-<subject>-<topic>` | Topic is often only implied |
| Sheet music | MusicXML fields; MIDI track names; PDF with music fonts (Maestro, Bravura, Opus) | MusicXML work title and composer; largest font in PDF | `<title>-<composer>-<part>` | Scans need OCR. Keep stop words: "You Are My Sunshine" |
| Slides | Title placeholder on slide 1 | First slide title (67% good, measured), else first line (75%, measured) | `<title>-<event or date>` | The first slide can be an agenda |
| Software documentation | Version numbers, code blocks, "installation" | Heading plus product and version | `<product>-<doc kind>-<version>` | |
| Source code | Shebang, syntax, package or class names | Module docstring, main type, package name | Keep conventional names: `main.go`, `Foo.java` | Renaming code breaks builds. Default to grouping, not renaming |
| Configuration | Known keys (`services:`, `[tool.poetry]`) | Match known schemas | Conventional name: `docker-compose.yaml` | Same risk as code; secrets inside |
| Logs | Timestamped lines | Program name plus first and last timestamp | `log-<program>-<start>-<end>` | |
| Spreadsheet, dataset | Sheet names, header row, title cell above the table | Title cell, else named sheet, else entity columns | `<title>`, else `<entity>-<columns>` | Weakest type measured: 17% good. Often no title exists |
| Email | Headers | Subject without `Re:`, plus sender and date | `<date>-<sender>-<subject>` | Subjects such as "hi"; MIME-encoded words must be decoded |

## Two defects in today's patterns

- **Stop words are deleted from titles.** That damages names people know. Keep them inside a chosen title and trim them only at the ends.
- **CSV names list columns.** `customer-first-name-last-company-city` describes a schema. The entity and the size, such as `customers-100-rows`, say more in fewer words.

## What a person would expect

Harvard Medical School's data management guide recommends 40 to 50 characters, the most important element first, and dates as `YYYYMMDD` or `YYYY-MM-DD`. The app's limit of 60 characters and its lower-case hyphen style fit that.
