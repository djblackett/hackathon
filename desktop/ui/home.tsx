import { useState } from 'react'
import { past, standing, words } from './job.ts'
import { Fold, useLoad } from './parts.tsx'
import { files, safe, short } from './state.ts'
import type { Desk, Progress, Recent } from './state.ts'

// What can be done, and what was done. Nothing here opens a file by itself.
export function StartPage({
  desk,
  job,
  busy,
  act,
  to,
}: {
  desk: Desk
  job?: Progress
  busy: boolean
  act: { choose: () => void; demo?: () => void; open: () => void; known: (r: Recent, part: boolean) => void; again: (r: Recent) => void }
  to: { job: () => void; resume: (id: number) => void }
}) {
  const [turn, next] = useState(0)
  const [error, fail] = useState('')
  // A job that ends changes the list.
  const { value: home, failed } = useLoad(`home ${turn} ${job?.Job} ${job?.Over}`, desk.home)
  const recent = home?.Recent ?? []
  const open = recent.filter((r) => r.CanGoOn && !r.Here)
  const rest = recent.filter((r) => !open.includes(r) && !r.Here)
  const running = job && !job.Over
  async function forget(r: Recent) {
    fail('')
    try {
      await desk.forget(r.ID)
      document.querySelector<HTMLElement>('.title')?.focus()
      next(turn + 1)
    } catch (e) {
      fail(words(e))
    }
  }
  const entry = (r: Recent) => (
    <li key={r.ID}>
      <h4>{safe(r.Title)}</h4>
      <div>
        {past(r)}
        <span className="muted">
          {!!r.found && ` · ${files(r.found)}`}
          {!!r.began && !r.began.startsWith('0001') && ` · ${new Date(r.began).toLocaleString()}`}
        </span>
      </div>
      <div className="does">
        {r.CanGoOn && <Act on={r} what="Resume…" off={busy || running} act={() => to.resume(r.ID)} />}
        {r.CanOpen && <Act on={r} what={r.CanGoOn ? 'Open earlier results' : 'Open results'} off={busy} act={() => act.known(r, false)} />}
        {r.CanPart && <Act on={r} what="Open the finished part" off={busy} act={() => act.known(r, true)} />}
        {!!r.roots?.length && <Act on={r} what="Analyse again…" off={busy || running} act={() => act.again(r)} />}
        <Act on={r} what="Remove from list" off={busy} act={() => forget(r)} />
      </div>
      <Fold title="Folders">
        {!!r.roots?.length && (
          <p>
            Source: <bdi>{r.roots.map(safe).join(', ')}</bdi>
          </p>
        )}
        <p>
          Results: <bdi>{safe(r.Dir)}</bdi>
        </p>
      </Fold>
    </li>
  )
  return (
    <main className="screen">
      <h2 tabIndex={-1} className="title">
        Start
      </h2>
      {running && (
        <section className="running" aria-label="Running analysis">
          <div className="does">
            <span>
              {standing(job)}: <bdi>{job.Roots?.map((r) => safe(short(r))).join(', ')}</bdi>
            </span>
            <button onClick={to.job}>Show progress</button>
          </div>
        </section>
      )}
      <section aria-label="Begin">
        <p>Finds out what files are, suggests names, and shows duplicates, versions and files that belong together. Your files are only read: nothing is renamed, moved or deleted.</p>
        <div className="does">
          <button className="primary" disabled={busy || running} onClick={act.choose}>
            Analyse a folder…
          </button>
          <button disabled={busy} onClick={act.open}>
            Open existing results…
          </button>
          {act.demo && (
            <button disabled={busy || running} onClick={act.demo}>
              Try the demo…
            </button>
          )}
        </div>
        {act.demo && <p className="muted">The demo is a folder of made-up files that came with this program.</p>}
        {running && <p className="muted">One analysis runs at a time.</p>}
      </section>
      {error && <p role="alert">{error}</p>}
      {failed && <p role="alert">Earlier analyses can’t be listed.</p>}
      {open.length > 0 && (
        <section aria-labelledby="unfinished">
          <h3 id="unfinished">Unfinished analyses</h3>
          <ul className="past">{open.map(entry)}</ul>
        </section>
      )}
      {home && (
        <section aria-labelledby="recent">
          <h3 id="recent">Recent analyses</h3>
          {rest.length ? (
            <>
              <ul className="past">{rest.map(entry)}</ul>
              <p className="muted">Removing an entry from the list deletes no files.</p>
            </>
          ) : (
            <p>{open.length ? 'No finished ones.' : 'None yet. Analyses that you run or open are listed here.'}</p>
          )}
        </section>
      )}
    </main>
  )
}

// Each entry has the same buttons, so their names say which one it is.
function Act({ on, what, off, act }: { on: Recent; what: string; off?: boolean; act: () => void }) {
  return (
    <button disabled={off} onClick={act} aria-label={`${what}: ${safe(on.Title)}`}>
      {what}
    </button>
  )
}
