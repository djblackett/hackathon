import type { ReactNode } from 'react'
import { count, files, kinds, safe, size } from './state.ts'
import type { Filter, Overview as Counts, Patch, Summary, View } from './state.ts'

// A number that leads to a list. Without anything to list it is only told.
function Line({ n, children, to, about }: { n: number; children: ReactNode; to?: () => void; about?: ReactNode }) {
  return (
    <li>
      {n > 0 && to ? (
        <button onClick={to}>
          <b>{count(n)}</b> {children}
        </button>
      ) : (
        <span>
          <b>{count(n)}</b> {children}
        </span>
      )}
      {about && <p>{about}</p>}
    </li>
  )
}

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
          <p>
            {files(o.files)}.{' '}
            {summary.Complete
              ? 'The analysis says that it is complete.'
              : 'The analysis says that it is incomplete, see the end of this page.'}{' '}
            All numbers come from the reports. Nothing was measured again.
          </p>
          <div className="cards">
            <section>
              <h3>What was read</h3>
              <p className="how">Recorded by the scan</p>
              <ul>
                <Line n={o.files} to={list('All files')}>
                  files analysed
                </Line>
                <Line n={o.damaged} to={list('Damage reported')} about="Something is missing or broken in them. Much of a damaged file can still be readable.">
                  with damage
                </Line>
                <Line n={o.unreadable} to={list('Could not be processed')} about="The scan could not read the file itself, whatever the cause. Damage is one cause of several.">
                  could not be processed
                </Line>
                <Line n={o.notRead} to={list('Incomplete reading')} about="A limit or a missing reader stopped the scan. Nothing says that these files are damaged.">
                  read incompletely
                </Line>
                {o.notExamined > 0 && (
                  <Line n={o.notExamined} to={list('Not reached by the scan')}>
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
              <h3>Names</h3>
              <p className="how">Inferred, and not checked by anyone</p>
              <p>
                <b>{files(o.own + o.borrowed)}</b>
                {share(o.own + o.borrowed)} {o.own + o.borrowed === 1 ? 'has' : 'have'} a proposed name. That says how many have
                one, not how many are right.
              </p>
              <ul>
                <Line n={o.own} to={list('Name from own evidence')}>
                  named from their own evidence
                </Line>
                <Line n={o.borrowed} to={list('Name from a related file')} about="Another file lent the name. Each needs a person’s decision.">
                  with a name from a related file
                </Line>
                <Line n={o.unnamed} to={list('No proposal')}>
                  without a proposal
                </Line>
              </ul>
              <h4>What the proposals still need</h4>
              <ul>
                <Line n={o.review?.check ?? 0} to={list('Name needs a close look')}>
                  open the file first
                </Line>
                <Line n={o.review?.confirm ?? 0} to={list('Name needs a glance')}>
                  well supported, a glance should do
                </Line>
              </ul>
            </section>
            <section>
              <h3>Exact duplicates</h3>
              <p className="how">Measured: equal checksums of all bytes</p>
              <ul>
                <Line n={o.equal.groups} to={() => jump('duplicates')}>
                  {o.equal.groups === 1 ? 'group' : 'groups'} of equal files
                </Line>
                <Line n={o.equal.files} to={list('With copies')}>
                  files in them
                </Line>
              </ul>
              {o.equal.groups > 0 && (
                <p>
                  All copies but one of each group take {size(o.equal.extra)} by arithmetic. {size(o.equal.stored)} of that are
                  known to be stored more than once
                  {o.equal.unlooked > 0 && `, and for ${files(o.equal.unlooked, 'group')} nobody looked`}. Neither number says
                  what is safe to free.
                </p>
              )}
            </section>
            <section>
              <h3>Related files and versions</h3>
              <p className="how">Inferred from what was compared</p>
              {o.related ? (
                <ul>
                  <Line n={o.related.files} to={list('With relations')} about="Besides equal files. Each relation shows how sure it is.">
                    files related to others
                  </Line>
                  <Line n={o.related.families} to={() => jump('versions', {})} about={`${files(o.related.versions)} in them, copies included.`}>
                    families of versions
                  </Line>
                  <Line n={o.related.orders?.complete ?? 0} to={() => jump('versions', { filter: 'Complete order' })}>
                    with a complete stated order
                  </Line>
                  <Line n={o.related.orders?.none ?? 0} to={() => jump('versions', { filter: 'No order' })}>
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
              <h3>Collections</h3>
              <p className="how">Inferred suggestions, not decisions</p>
              {o.collections ? (
                <>
                  <ul>
                    <Line n={o.collections.all} to={() => jump('collections', { kind: '' })}>
                      proposed, for all reasons
                    </Line>
                    <Line n={o.collections.doubtful} to={() => jump('collections', { kind: '', filter: 'With doubts' })} about="They contradict themselves, or a member fits elsewhere too.">
                      with doubts
                    </Line>
                    <Line n={o.collections.several} to={list('In several collections')}>
                      files in several collections
                    </Line>
                    <Line n={o.collections.unsettled} to={list('Fits several, joined none')}>
                      files that fit several others and joined none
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
                          to={() => (k === 'versions' ? jump('versions', {}) : k === 'equal-files' ? jump('duplicates') : jump('collections', { kind: k }))}
                        >
                          {kinds[k].toLowerCase()}
                        </Line>
                      ))}
                  </ul>
                  <h4>Decided by a person</h4>
                  <p>
                    {o.collections.progress.accepted + o.collections.progress.rejected
                      ? `${count(o.collections.progress.accepted)} accepted, ${count(o.collections.progress.rejected)} rejected.`
                      : 'None yet.'}
                    {o.collections.progress.stale > 0 && ` ${count(o.collections.progress.stale)} earlier decisions no longer count, because the files changed.`}{' '}
                    This window cannot record decisions.
                  </p>
                </>
              ) : (
                <p>Unknown. This review holds no collections.</p>
              )}
            </section>
            <section>
              <h3>What is missing</h3>
              <p className="how">Recorded by the scan</p>
              {!o.gaps?.length && !o.parts?.length && <p>The reports name nothing that is missing.</p>}
              {!!o.parts?.length && (
                <>
                  <h4>Optional parts that were not available</h4>
                  <ul>
                    {o.parts.map((p, i) => (
                      <li key={i}>
                        <span>
                          <b>{safe(parts[p.part] ?? p.part)}</b>: {safe(p.detail)}
                        </span>
                        {p.help && <p>{safe(p.help)}</p>}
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
                      <h4>{chosen ? 'Not asked for' : 'Left out or incomplete'}</h4>
                      <ul>
                        {some.map((g, i) => (
                          <li key={i}>
                            <span>{safe(g.what)}</span>
                            <p>from the report of {reports[g.report] ?? safe(g.report)}</p>
                          </li>
                        ))}
                      </ul>
                    </div>
                  )
                )
              })}
            </section>
            <section>
              <h3>Types</h3>
              <p className="how">Recognised from the content</p>
              <ul>
                {Object.entries(o.types ?? {})
                  .sort((a, b) => b[1]! - a[1]!)
                  .map(([type, n]) => (
                    <Line key={type} n={n!} to={() => jump('files', { only: { label: type === 'other' ? 'other types' : safe(type), query: { types: [type] } } })}>
                      {type === 'other' ? 'of another or an unknown type' : safe(type)}
                    </Line>
                  ))}
              </ul>
            </section>
          </div>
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
