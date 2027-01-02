import type { ReactNode } from 'react'
import { Chip, Fold } from './parts.tsx'
import { count, files, kinds, safe, size } from './state.ts'
import type { Filter, Overview as Counts, Patch, Summary, View } from './state.ts'

// A number that leads to a list. Without anything to list it is only told.
function Line({ n, children, to }: { n: number; children: ReactNode; to?: () => void }) {
  return (
    <li>
      {n > 0 && to ? (
        <button className="to" onClick={to}>
          <b>{count(n)}</b> {children}
        </button>
      ) : (
        <span>
          <b>{count(n)}</b> {children}
        </span>
      )}
    </li>
  )
}
// What a card counts, and how that was found out.
const Head = ({ children, how }: { children: ReactNode; how: string }) => (
  <div className="head">
    <h3>{children}</h3>
    <span className="how">{how}</span>
  </div>
)
const states: Record<string, string> = { completed: 'Analysis complete', 'completed-with-warnings': 'Analysis finished, with gaps', cancelled: 'Analysis stopped before its end', interrupted: 'Analysis was interrupted', failed: 'Analysis failed' }

// Numbers of the reports, each with a way to what it counts. Measured and
// inferred ones stand apart, and each says what it does not mean.
export function Overview({
  summary,
  counts: o,
  failed,
  jump,
}: {
  summary: Summary
  counts?: Counts
  failed: boolean
  jump: (view: View, patch?: Patch[keyof Patch]) => void
}) {
  const list = (filter: Filter) => () => jump('files', { filter })
  const byKind = (o?.collections?.kinds ?? {}) as Record<string, number>
  const share = (n: number) => (o?.files ? ` (${Math.round((100 * n) / o.files)} %)` : '')
  return (
    <div className="overview" tabIndex={0} role="region" aria-label="Overview">
      <h2 tabIndex={-1} className="title">
        Overview
      </h2>
      <div role="status">{failed ? '' : o ? '' : 'Counting…'}</div>
      {failed && <p role="alert">The overview cannot be shown. Reopen the review.</p>}
      {o && (
        <>
          <div className="chips">
            <b>{files(o.files)}</b>
            <Chip tone={summary.Complete && summary.State !== 'completed-with-warnings' ? 'good' : 'warn'}>
              {states[summary.State] ?? (summary.State ? 'Stored state: ' + safe(summary.State) : summary.Complete ? 'Analysis complete' : 'Analysis incomplete')}
            </Chip>
            <span className="muted">
              Source: <bdi>{summary.Roots?.map(safe).join(', ') || 'not in this report'}</bdi>
            </span>
          </div>
          <div className="cards">
            <section>
              <Head how="Inferred, unchecked">Names</Head>
              <ul>
                <Line n={o.own} to={list('Named from own evidence')}>
                  named from own evidence{share(o.own)}
                </Line>
                <Line n={o.borrowed} to={list('Named from a related file')}>
                  named from a related file{share(o.borrowed)}
                </Line>
                <Line n={o.unnamed} to={list('No proposed name')}>
                  without a proposed name
                </Line>
              </ul>
              <h4>To review</h4>
              <ul>
                <Line n={o.review?.check ?? 0} to={list('Needs review')}>
                  need review
                </Line>
                <Line n={o.review?.confirm ?? 0} to={list('Needs a quick check')}>
                  need a quick check
                </Line>
              </ul>
            </section>
            <section>
              <Head how="Measured">Exact duplicates</Head>
              <ul>
                <Line n={o.equal.groups} to={() => jump('duplicates', {})}>
                  {o.equal.groups === 1 ? 'group' : 'groups'} of identical files
                </Line>
                <Line n={o.equal.files} to={list('With copies')}>
                  files in them
                </Line>
              </ul>
              {o.equal.groups > 0 && (
                <p className="muted">
                  {size(o.equal.extra)} in all copies but one of each, {size(o.equal.stored)} of it known to be stored more than once
                  {o.equal.unlooked > 0 && ` (unknown for ${files(o.equal.unlooked, 'group')})`}. Not a measure of what is safe to free.
                </p>
              )}
            </section>
            <section>
              <Head how="Inferred">Related files and versions</Head>
              {o.related ? (
                <ul>
                  <Line n={o.related.files} to={list('With relations')}>
                    files related to others
                  </Line>
                  <Line n={o.related.families} to={() => jump('versions', {})}>
                    families of versions
                  </Line>
                  <Line n={o.related.orders?.complete ?? 0} to={() => jump('versions', { filter: 'Complete order' })}>
                    with a complete stated order
                  </Line>
                  <Line n={o.related.orders?.none ?? 0} to={() => jump('versions', { filter: 'No stated order' })}>
                    without any stated order
                  </Line>
                  <Line n={o.related.contradictory} to={() => jump('versions', { filter: 'Contradictory statements' })}>
                    with contradictory statements
                  </Line>
                </ul>
              ) : (
                <p>Unknown. This review holds no report about relations.</p>
              )}
            </section>
            <section>
              <Head how="Suggestions">Collections</Head>
              {o.collections ? (
                <>
                  <ul>
                    <Line n={o.collections.all} to={() => jump('collections', { kind: '' })}>
                      suggested, for all reasons
                    </Line>
                    <Line n={o.collections.doubtful} to={() => jump('collections', { kind: '', filter: 'With doubts' })}>
                      with doubts
                    </Line>
                    <Line n={o.collections.several} to={list('In several collections')}>
                      files in several collections
                    </Line>
                    <Line n={o.collections.unsettled} to={list('Fits several groups')}>
                      files that fit several others, grouped with none
                    </Line>
                    <Line n={o.collections.without} to={list('In no collection')}>
                      files in no collection
                    </Line>
                  </ul>
                  <h4>By reason</h4>
                  <ul>
                    {Object.keys(kinds)
                      .filter((k) => byKind[k])
                      .map((k) => (
                        <Line
                          key={k}
                          n={byKind[k]}
                          to={() => (k === 'versions' ? jump('versions', {}) : k === 'equal-files' ? jump('duplicates', {}) : jump('collections', { kind: k }))}
                        >
                          {kinds[k].toLowerCase()}
                        </Line>
                      ))}
                  </ul>
                  <h4>Decisions</h4>
                  <p>
                    {o.collections.progress.accepted + o.collections.progress.rejected
                      ? `${count(o.collections.progress.accepted)} accepted, ${count(o.collections.progress.rejected)} rejected.`
                      : 'All unreviewed.'}
                    {o.collections.progress.stale > 0 && ` ${count(o.collections.progress.stale)} earlier decisions no longer count, because the files changed.`}{' '}
                    <span className="muted">This window can’t record decisions yet.</span>
                  </p>
                </>
              ) : (
                <p>Unknown. This review holds no collections.</p>
              )}
            </section>
            <section>
              <Head how="Recorded">Reading</Head>
              <ul>
                <Line n={o.files} to={list('All files')}>
                  files analysed
                </Line>
                <Line n={o.damaged} to={list('Damage reported')}>
                  damaged
                </Line>
                <Line n={o.unreadable} to={list('Could not be processed')}>
                  could not be processed
                </Line>
                <Line n={o.notRead} to={list('Incomplete reading')}>
                  read incompletely
                </Line>
                {o.notExamined > 0 && (
                  <Line n={o.notExamined} to={list('Not reached')}>
                    not reached before the scan ended
                  </Line>
                )}
              </ul>
              {!!o.reasons?.length && (
                <>
                  <h4>Why reading was incomplete</h4>
                  <ul>
                    {o.reasons.map((r) => (
                      <Line key={r.why} n={r.files} to={() => jump('files', { only: { label: `“${safe(r.why)}”`, query: { reasons: [r.why] } } })}>
                        {safe(r.why)}
                      </Line>
                    ))}
                  </ul>
                </>
              )}
            </section>
            <section>
              <Head how="From contents">Types</Head>
              <ul>
                {Object.entries(o.types ?? {})
                  .sort((a, b) => b[1]! - a[1]!)
                  .map(([type, n]) => (
                    <Line key={type} n={n!} to={() => jump('files', { only: { label: type === 'other' ? 'other types' : safe(type), query: { types: [type] } } })}>
                      {type === 'other' ? 'other or unknown' : safe(type)}
                    </Line>
                  ))}
              </ul>
            </section>
            <section>
              <Head how="Recorded">Not covered</Head>
              {!o.gaps?.length && !o.parts?.length && <p>The reports name no gaps.</p>}
              {!!o.parts?.length && (
                <>
                  <h4>Optional parts that were not available</h4>
                  <ul>
                    {o.parts.map((p, i) => (
                      <li key={i}>
                        <b>{safe(parts[p.part] ?? p.part)}</b>: {safe(p.detail)}
                        {p.help && <div className="muted">{safe(p.help)}</div>}
                      </li>
                    ))}
                  </ul>
                </>
              )}
              {[false, true].map((chosen) => {
                const some = o.gaps?.filter((g) => !!g.chosen === chosen) ?? []
                return (
                  !!some.length && (
                    <div key={String(chosen)}>
                      <h4>{chosen ? 'Turned off for this analysis' : 'Left out or incomplete'}</h4>
                      <ul>
                        {some.map((g, i) => (
                          <li key={i}>
                            {safe(g.what)} <span className="muted">({reports[g.report] ?? safe(g.report)})</span>
                          </li>
                        ))}
                      </ul>
                    </div>
                  )
                )
              })}
            </section>
          </div>
          <Fold title="What these numbers mean">
            <ul>
              <li>All numbers come from the reports. Nothing was measured again.</li>
              <li>The number of proposed names says how many files have one, not how many are right. A name from a related file needs a person’s decision.</li>
              <li>Damaged: something is missing or broken. Much of such a file can still be readable.</li>
              <li>Could not be processed: the scan could not read the file, whatever the cause.</li>
              <li>Read incompletely: a limit or a missing reader stopped the scan. That is no sign of damage.</li>
              <li>A collection has doubts if it contradicts itself, or if a member fits elsewhere too.</li>
            </ul>
          </Fold>
        </>
      )}
    </div>
  )
}

const reports: Record<string, string> = { names: 'names', relations: 'relations', combined: 'names from related files', collections: 'collections' }
const parts: Record<string, string> = {
  ocr: 'Text recognition',
  pages: 'Pages of PDF files',
  ocr2: 'Second text recognition',
  labels: 'Labels for pictures',
  describe: 'Descriptions of pictures',
}
