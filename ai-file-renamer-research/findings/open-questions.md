# Promising but unproven

Deliverable 11. Each needs an experiment before it earns code. Ordered by how much the answer would change the plan.

| # | Question | Why it might work | Experiment | Stop if |
|---:|---|---|---|---|
| 1 | **How much better does an LLM name files, given the same good text?** | Generation can fuse facts that no single line holds | Same 120 files; one local and one cloud model, given PDFium text; blind human rating | The LLM wins by under 10 points on files the ranker already accepts |
| 2 | Can an LLM **choose** among ranked candidates instead of writing? | A good candidate exists for 88% of files, and choosing cannot invent facts | Give the top 10 candidates as a numbered list; compare with free writing | No better than the ranker |
| 3 | Does the new `ledongthuc/pdf` close the PDF gap? | Its page now documents styled text and error-returning methods | Update on a branch, rerun 484 PDFs | Over 95% readable means PDFium is optional |
| 4 | How quickly does it learn one user's taste? | paperless-ngx shows that small models learn from few labels | Refit the weights from accepted and rejected names; plot quality against 10, 30, 100 labels | No gain by 100 |
| 5 | Can one identified file help name its neighbours? | Recovered files share templates, projects and letterheads | Hide names in a known folder tree, name with and without group evidence | More wrong names than new right ones |
| 6 | Do PhotoRec sector numbers help? | Names such as `f823939887` encode disk position, and neighbours may have been written together | Correlate position with folder on a test disk image | No correlation |
| 7 | Can photos be named by group and event? | People remember events, not objects | Group by capture time and similarity; ask for one label per group | More than one prompt per 30 photos |
| 8 | Does small NER beat patterns on business documents? | It handles unseen names | 100 invoices, letters and contracts, field accuracy | Under 5 points gain |
| 9 | Zero-shot labels for photos | A fixed list avoids invented detail | 200 personal photos, 40 labels | Precision under 90% at useful coverage |
| 10 | Learned choice of the next step | The research field exists (active feature acquisition) | Log cost and gain per step for 5,000 files, then compare a learned policy with fixed rules | Saves under 15% of time |

For question 10 a survey of the field notes that greedy, one-step choices often do well. So start with fixed rules and a cost table, and learn later if the logs justify it.
