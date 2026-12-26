# Confidence and escalation

Deliverable 6. A proposal, with the measured facts it rests on.

## What is wrong now

One number mixes "I know the file type", "I found text" and "this is a good name". It comes from the snippet's label, not its content. Accepted names were 45% good. After an LLM call it is set to 1.

## Three questions, three numbers

| Number | Question | Estimated from |
|---|---|---|
| `PType` | Do I know what kind of file this is? | Signature, container check, agreement between detectors |
| `PSubject` | Do I know what it is about? | Whether the chosen phrase recurs, is distinctive, and is backed by an independent source |
| `PName` | Would the owner accept this name? | A calibrated model over all ranker features |

They fail differently, and each failure has its own remedy:

| Pattern | Meaning | Next step |
|---|---|---|
| Type low | Damaged or rare format | Magika, recovery scan, Tika |
| Type high, subject low, little text | Scan or image | OCR |
| Type high, subject low, much text | No title in the text | Group evidence, then LLM |
| Subject high, name low | Right topic, clumsy phrase | Template, or an LLM asked to shorten |
| All high | | Accept |
| All low, nothing left to try | Unidentifiable | Leave it, with facts: `unidentified-pdf-3pages-2009` |

## Combining sources

Use **logistic regression over features**, not hand-added weights. It is explainable, takes 17 numbers, and can be refitted from the user's reviews.

Dempster-Shafer and full Bayesian networks need independence assumptions or probabilities that this project cannot supply. A learned pairwise ranker is a later option, once there are 1,000 labels.

**Dependence matters.** An HTML `<title>`, `og:title` and `h1` usually come from one template, so their agreement proves little. Give each candidate an origin (embedded, body, OCR, group, LLM), and count agreement only across origins.

## Embedded titles

47% were wrong in the sample, so:

1. **Reject** by pattern: `Microsoft Word -`, `Slide 1`, `Untitled`, file paths, bare file names, "template".
2. **Corroborate**: require most of the title's content words in the first pages. Stale titles fail this test.
3. **Contradiction**: if a name, number, place or year in the title differs from the body, trust the body and record the conflict.

## Resolving conflicts

| Conflict | Rule |
|---|---|
| Extension against signature | Signature wins; note it |
| Embedded title against first page | First page, unless the title is corroborated |
| Several dates | Prefer one labelled as the document's date. Filesystem dates last, and never in recovery mode |
| OCR against embedded text | Embedded text, unless it fails a language check |
| LLM against evidence | Reject any LLM word absent from the evidence, unless it is a generic type word |

## The decision

Let `p` be the calibrated `PName`. Accept when the expected harm of a wrong name is less than the cost of doing more:

```text
accept if (1 - p) * cost_wrong < cost of the cheapest useful next step
```

The user picks a policy, not a number:

| Policy | Meaning | Starting threshold on `p` |
|---|---|---|
| Careful | A wrong name is worse than none | 0.80 |
| Balanced | | 0.60 |
| Fill everything | Any hint beats a random name | 0.40, marked with `~` or a tag |

**Be honest about what these deliver today.** On the 116 test documents, 0.60 accepted 52% of files at 75% good, and 0.80 accepted 18% at 76%. Nothing reached 90%. So until the evaluation set grows, even accepted names should be applied as reviewable copies, which the app already does well.

## Order of decisions

1. **Accept a local name** if `p` clears the policy, no conflict is open, and the type is known.
2. **Do more local work** if a listed step can fill what is missing.
3. **Use a specialised model** (OCR, NER) if step 2 points to it.
4. **Ask an LLM** only if all hold: the privacy profile allows it; there are 8 or more content words; no candidate cleared the policy; budget remains.
5. **Ask a person** if the file looks valuable: many pages, many copies, a photo group. Group similar questions into one.
6. **Leave unidentified** otherwise. This is a correct result, not a failure.

## Handling the LLM's answer

- First ask it to **choose** from the top candidates by number, and to write a name only if none fits.
- Accept one line in the expected form. Treat an empty or malformed answer as no answer.
- Check that its content words occur in the evidence.
- Score it with the same model, with origin "llm" as a feature. **Never set it to 1.** LLMs that state their own confidence tend to be overconfident (demonstrated, Xiong et al.).

## Calibration

- Fit Platt scaling, two parameters, on held-out data. Isotonic regression needs far more labels.
- Track expected calibration error and a risk-coverage curve in CI.
- Add a per-type offset only when a type has 50 or more labels. Until then share one model.
- At a few hundred labels, consider conformal prediction, which can bound the error rate for files similar to the calibration set. It does not protect against a different kind of disk.

## Files unlike the training data

Treat a file as unfamiliar when its language is not covered, most words are unseen, more than 40% of its characters are digits, or its type has no labels. Then cap `p` at 0.5, which sends it to review rather than to a wrong name.
