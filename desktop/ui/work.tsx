import { useEffect, useRef, useState } from 'react'
import { abilities, about, far, read, ready, spares, stage, standing, steps, time, words } from './job.ts'
import { Fold, useLoad } from './parts.tsx'
import { count, files, safe, short } from './state.ts'
import type { Adapter, Desk, Filter, GoingOn, Patch, Progress, Summary, View } from './state.ts'

export type Start = { view: View; patch?: Patch[keyof Patch] }

// An analysis while it runs, and what came of it.
export function Work({
  api,
  p,
  lost,
  summary,
  busy,
  show,
  results,
  home,
  resume,
}: {
  api: Adapter
  p: Progress
  lost: boolean // the last questions got no answer
  summary: Summary | null
  busy: boolean
  show: (at?: Start) => void // the results that are open
  results: () => void // opens those of this job
  home: () => void
  resume: () => void
}) {
  const [error, fail] = useState('')
  const title = useRef<HTMLHeadingElement>(null)
  const mine = summary?.Place === p.Place ? summary : null
  const can = useLoad(`doing ${p.Job}`, () => api.desk.doing(p.Job)).value
  const ran = can?.filter((a) => a.on && a.standing !== 'missing' && a.standing !== 'model') ?? []
  const not = can?.filter((a) => !ran.includes(a)) ?? []
  // The button that stopped it is gone at the end, and the focus with it.
  useEffect(() => {
    if (p.Over && (document.activeElement === document.body || !document.activeElement)) title.current?.focus()
  }, [p.Over])
  async function stop() {
    fail('')
    try {
      await api.desk.stop(p.Job)
    } catch (e) {
      fail(words(e))
    }
  }
  const names = p.Roots?.map((r) => safe(short(r))).join(' · ')
  const at = p.Steps?.findIndex((s) => s.state === 'running') ?? -1
  const stopping = p.State === 'cancelling'
  return (
    <main className="screen">
      <h2 tabIndex={-1} className="title" ref={title}>
        {standing(p)}
      </h2>
      {/* Told once for each step. The numbers below change too often to be read aloud. */}
      <p className="hide" role="status">
        {standing(p)}
        {!p.Over && !stopping && at >= 0 ? `. Step ${at + 1} of ${p.Steps!.length}: ${steps[p.Steps![at].name] ?? ''}` : ''}
      </p>
      <p>
        <bdi>{names}</bdi>
      </p>
      {lost && !p.Over && <p role="alert">The window gets no news of the analysis. It may still be running.</p>}
      {error && <p role="alert">{error}</p>}
      {!p.Over && (
        <>
          <section aria-label="Progress">
            <ol className="steps">
              {p.Steps?.map((s, i) => (
                <li key={s.name} className={s.state} aria-current={i === at ? 'step' : undefined}>
                  {steps[s.name] ?? safe(s.name)} <span className="sure">{{ done: 'done', running: 'now', stopped: 'stopped', waiting: '' }[s.state]}</span>
                </li>
              ))}
            </ol>
            {p.Stage && !p.Saving && (
              <>
                <p>
                  {stage(p.Stage)}
                  {far(p) && <>: {far(p)}</>}
                </p>
                <progress aria-label={stage(p.Stage)} {...(p.Total && p.Stage !== 'looks' ? { value: p.Done, max: p.Total } : {})} />
              </>
            )}
            <p className="muted">The bar covers this part of the work only. Parts differ much in length.</p>
            <dl className="numbers">
              <dt>Files</dt>
              <dd>{read(p.Counts).join(', ')}</dd>
              <dt>Time so far</dt>
              <dd>{time(p.Seconds)}</dd>
              {p.LeftSeconds >= 0 && (
                <>
                  <dt>Left of this part</dt>
                  <dd>{about(p.LeftSeconds)}, if it goes on at its present pace</dd>
                </>
              )}
              <dt>At the same time</dt>
              <dd>up to {files(p.Workers)}</dd>
              {p.Kept > 0 && (
                <>
                  <dt>Kept from before</dt>
                  <dd>{files(p.Kept, 'partial result')}, used for files that are still the same. All files are opened again.</dd>
                </>
              )}
              {!!p.Warnings?.length && (
                <>
                  <dt>Notes so far</dt>
                  <dd>{count(p.Warnings.length)}, listed at the end</dd>
                </>
              )}
            </dl>
          </section>
          {stopping ? (
            <p>
              No new work is started. {p.Saving ? 'The results so far are being written.' : 'Running processes end or are ended.'} {time(p.StopSeconds)} so far.
            </p>
          ) : (
            <div className="does">
              <button onClick={stop}>Stop analysis</button>
            </div>
          )}
          <p className="muted">
            After stopping you can open what was read so far, and resume later. Closing this window ends the analysis. The processes that read the files
            have your permissions and are not contained.
          </p>
        </>
      )}
      {p.Over && (
        <>
          {p.Problem && <p role="alert">{safe(p.Problem)}</p>}
          {!p.Results && !p.Problem && <p>The finished part is kept. Nothing was done to your files.</p>}
          {p.Results && mine && <Found api={api} summary={mine} show={show} />}
          <div className="does">
            {p.Results &&
              (mine ? (
                <button className="primary" onClick={() => show()}>
                  Open overview
                </button>
              ) : (
                <button className="primary" disabled={busy} onClick={results}>
                  Open results
                </button>
              ))}
            {p.GoOn && (
              <button className="primary" disabled={busy} onClick={resume}>
                Resume…
              </button>
            )}
            {p.Part && (
              <button disabled={busy} onClick={results}>
                Open the finished part
              </button>
            )}
            <button onClick={home}>Start page</button>
          </div>
          <section aria-labelledby="done">
            <h3 id="done">What was done</h3>
            <dl className="numbers">
              <dt>Files</dt>
              <dd>{read(p.Counts).join(', ')}</dd>
              <dt>Time</dt>
              <dd>
                {time(p.Seconds)}
                {p.StopSeconds > 0 && `, ${time(p.StopSeconds)} of it to stop`}
              </dd>
              <dt>Steps</dt>
              <dd>
                {p.Steps?.map((s) => `${steps[s.name] ?? safe(s.name)}: ${{ done: 'done', stopped: 'not finished', waiting: 'not begun', running: 'not finished' }[s.state] ?? 'unknown'}`).join('. ')}.
              </dd>
              <dt>Results in</dt>
              <dd>
                <bdi>{safe(p.Place)}</bdi>
              </dd>
            </dl>
            {ran.length > 0 && p.Results && (
              <Fold title="What was looked for">
                <ul>
                  {ran.map((a) => (
                    <li key={a.id}>{abilities[a.id]?.title ?? safe(a.id)}</li>
                  ))}
                </ul>
              </Fold>
            )}
            {not.length > 0 && p.Results && (
              <Fold title={`Not looked for (${count(not.length)})`}>
                <ul>
                  {not.map((a) => (
                    <li key={a.id}>
                      {abilities[a.id]?.title ?? safe(a.id)}: {a.on ? ready(a).toLowerCase() : 'not chosen'}
                    </li>
                  ))}
                </ul>
                <p className="muted">A new analysis of the same folders can include more. These results stay.</p>
              </Fold>
            )}
            {!!p.Warnings?.length && (
              <Fold title={`Gaps and notes (${count(p.Warnings.length)})`}>
                <ul>
                  {p.Warnings.map((w, i) => (
                    <li key={i}>{safe(w)}</li>
                  ))}
                </ul>
              </Fold>
            )}
          </section>
        </>
      )}
    </main>
  )
}

// The way from the end of an analysis to its results.
function Found({ api, summary, show }: { api: Adapter; summary: Summary; show: (at: Start) => void }) {
  const { value: o, failed } = useLoad(`found ${summary.Session}`, () => api.overview(summary.Session))
  if (failed) return <p role="alert">The results can’t be counted. Open the overview.</p>
  if (!o) return <p>Counting the results…</p>
  const list = (filter: Filter): Start => ({ view: 'files', patch: { filter } })
  const lines: [number, string, string, Start][] = [
    [o.own + o.borrowed, 'file with a proposed name', 'files with a proposed name', { view: 'files' }],
    [o.review?.check ?? 0, 'name needs review', 'names need review', list('Needs review')],
    [o.equal.groups, 'group of exact duplicates', 'groups of exact duplicates', { view: 'duplicates', patch: {} }],
    [o.related?.files ?? 0, 'file related to others', 'files related to others', list('With relations')],
    [o.related?.families ?? 0, 'family of versions', 'families of versions', { view: 'versions', patch: {} }],
    [o.collections?.all ?? 0, 'suggested collection', 'suggested collections', { view: 'collections', patch: { kind: '' } }],
    [o.damaged, 'file with damage', 'files with damage', list('Damage reported')],
    [o.notRead, 'file read incompletely', 'files read incompletely', list('Incomplete reading')],
    [o.unreadable, 'file could not be processed', 'files could not be processed', list('Could not be processed')],
  ]
  return (
    <section aria-labelledby="found">
      <h3 id="found">What was found in {files(o.files)}</h3>
      <ul className="found">
        {lines.map(([n, one, many, at]) => (
          <li key={many}>
            {n > 0 ? (
              <button className="to" onClick={() => show(at)}>
                <b>{count(n)}</b> {n === 1 ? one : many}
              </button>
            ) : (
              <span>
                <b>0</b> {many}
              </span>
            )}
          </li>
        ))}
      </ul>
      <p className="muted">These are findings, not facts: a proposed name can be wrong, and identical files are not necessarily needless.</p>
    </section>
  )
}

// What going on with an earlier analysis means, before it starts.
export function Resume({
  desk,
  id,
  busy,
  back,
  goOn,
  again,
}: {
  desk: Desk
  id: number
  busy: boolean
  back: () => void
  goOn: (trusted: boolean) => void
  again: () => void
}) {
  const [trusted, trust] = useState(false)
  const { value: g, failed } = useLoad(`resume ${id}`, () => desk.lookAt(id))
  const on = g?.Abilities?.filter((a) => a.on) ?? []
  return (
    <main className="screen">
      <h2 tabIndex={-1} className="title">
        Resume an analysis
      </h2>
      {failed && <p role="alert">The record of this analysis can’t be read. Start a new one.</p>}
      {!g && !failed && <p role="status">Looking at what is there…</p>}
      {g && (
        <>
          <p>
            <b>{safe(g.Title)}</b>
          </p>
          <ul className="past">
            {g.roots?.map((r) => (
              <li key={r}>
                <bdi>{safe(r)}</bdi>
              </li>
            ))}
          </ul>
          {g.problem ? (
            <div role="alert">
              <p>It can’t be resumed: {safe(g.problem)}</p>
            </div>
          ) : (
            <>
              <p>
                Same folders, same settings, same place. {spares(g.Abilities ?? [])}
              </p>
              <p>
                Results in: <bdi>{safe(g.Dir)}</bdi>
              </p>
              {!!g.far?.length && (
                <p className="warn">
                  These folders are on another computer: <bdi>{g.far.map(safe).join(' · ')}</bdi>. Resuming connects to it. Resume only
                  if you know it.
                </p>
              )}
              {g.replaces && <p>The results of an earlier, finished analysis are in the same folder. They stay until the new ones are complete.</p>}
              {on.length > 0 && <p>It looks for: {on.map((a) => (abilities[a.id]?.title ?? safe(a.id)).toLowerCase()).join(', ')}.</p>}
              {!!g.lost?.length && (
                <p className="warn">
                  Not available any more: {g.lost.map(safe).join(', ')}. What they had finished is kept, and the other files stay
                  without it.
                </p>
              )}
              <p>
                <b>The processes that read the files are not contained.</b> They have your permissions, so analyse only files that you trust.
              </p>
              {g.Contained && (
                <div className="warn">
                  <p>Contained mode is on, but it covers previews only, not an analysis.</p>
                  <label>
                    <input type="checkbox" checked={trusted} onChange={(e) => trust(e.target.checked)} /> I trust these files. Analyse them without containment.
                  </label>
                </div>
              )}
            </>
          )}
        </>
      )}
      <div className="does">
        {g && !g.problem && (
          <button className="primary" disabled={busy || (g.Contained && !trusted)} onClick={() => goOn(trusted)}>
            Resume
          </button>
        )}
        {!!g?.roots?.length && (
          <button disabled={busy} onClick={again}>
            New analysis with other settings…
          </button>
        )}
        <button onClick={back}>Back</button>
      </div>
    </main>
  )
}

// Shown when a person closes the window while an analysis runs. Escape and the
// first button go on working.
export function Closing({ p, answer }: { p: Progress; answer: (stop: boolean) => void }) {
  const box = useRef<HTMLDialogElement>(null)
  const [stopping, stop] = useState(false)
  const open = p.Closing || stopping
  useEffect(() => {
    const d = box.current!
    if (open && !d.open) d.showModal()
    if (!open && d.open) d.close()
  }, [open])
  return (
    <dialog
      ref={box}
      aria-labelledby="closing"
      onCancel={(e) => {
        e.preventDefault()
        if (!stopping) answer(false)
      }}
    >
      <h2 id="closing">{stopping ? 'Stopping the analysis' : 'The analysis is still running'}</h2>
      {stopping ? (
        <p role="status">{p.Over ? 'Everything is saved. The window closes.' : 'What is finished is being saved. The window closes by itself.'}</p>
      ) : (
        <>
          <p>It needs this window. Stop it now and resume later, or keep the window open, perhaps minimised.</p>
          <div className="does">
            <button autoFocus onClick={() => answer(false)}>
              Keep the window open
            </button>
            <button
              onClick={() => {
                stop(true)
                answer(true)
              }}
            >
              Stop, save and close
            </button>
          </div>
        </>
      )}
    </dialog>
  )
}
