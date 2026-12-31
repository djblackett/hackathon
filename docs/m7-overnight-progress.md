# M7 · Progress of the overnight run

Branch `feature/m7-damaged-file-content-recovery`, from `f94e7dc`. Scope: M7.0, M7a, M7b and M7c, in this order. M7d and M7e are not part of it.

## Stop conditions

**A stage starts only when the one before it is validated, committed and pushed.** M7a comes first among the parts that are built.

| Stop | When |
|---|---|
| this stage, keep what works | its naming misses the target on held-out files. The extraction stays, and the naming is lowered or removed |
| this format | it can't be read within the limits for time, memory and expanded size. It is documented as unsupported |
| the whole run | a source file changes; ordinary analysis of healthy files changes; a failing check can't be fixed; or something needs a decision by the owner |
| new work | time or usage runs short. The smallest coherent part is finished, validated and pushed, and the rest is listed here |

Rules are fixed and committed before held-out files are measured. They aren't changed afterwards to improve a result.

## State

| Stage | State |
|---|---|
| M7.0 inventory | done, [report](m7-0.md) |
| M7a text from damaged PDFs | in progress |
| M7b entries of damaged ZIP and Office files | not started |
| M7c export of whole parts | not started |

**Next:** read PDF objects without the cross-reference table, in the disposable worker.
