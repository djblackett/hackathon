import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { Collections, Duplicates, Files, Versions } from './lists.tsx'
import { Overview } from './overview.tsx'
import { useLoad } from './parts.tsx'
import { AsIGo } from './preview.tsx'
import { leave, safe, slots, views, visit, zoom } from './state.ts'
import type { Adapter, Patch, Slots, Summary, Trip, View } from './state.ts'
import { native } from './native'

const root = createRoot(document.getElementById('root')!)
native()
  .then((api) => root.render(<App api={api} />))
  .catch(() => {
    root.render(<p role="alert">Native connection failed. Restart File review.</p>)
  })

// Wails turns the keys of the browser off, and with them those for larger text.
let zoomed = 1
document.addEventListener('keydown', (e) => {
  const to = (e.ctrlKey || e.metaKey) && !e.altKey ? zoom(zoomed, e.key) : undefined
  if (to === undefined) return
  e.preventDefault()
  zoomed = to
  document.documentElement.style.setProperty('zoom', String(to))
  document.documentElement.style.setProperty('--zoom', String(to))
})

function App({ api }: { api: Adapter }) {
  const [summary, show] = useState<Summary | null>(null)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const openButton = useRef<HTMLButtonElement>(null)
  useEffect(() => {
    if (!summary && !busy) openButton.current?.focus()
  }, [summary, busy])
  async function open() {
    setBusy(true)
    setError('')
    try {
      show(await api.open())
    } catch (reason) {
      // Only display known error categories. Native exceptions can include private paths.
      const message = String(reason)
      if (message.includes('job.json'))
        setError('Unsupported or corrupt job.json. Choose a compatible review.')
      else if (message.includes('selection failed'))
        setError('Cannot access the folder picker. Check permissions.')
      else
        setError(
          'Choose a readable review folder with a supported names.json and valid companion reports. Links and analysis plans are refused.',
        )
    } finally {
      setBusy(false)
    }
  }
  async function close() {
    show(null)
    setBusy(true)
    try {
      await api.close()
    } catch {
      setError('Could not close the review. Restart File review.')
    } finally {
      setBusy(false)
    }
  }
  return (
    <>
      <header>
        <h1>File review</h1>
        {summary ? (
          <button onClick={close}>Close review</button>
        ) : (
          <button className="primary" ref={openButton} disabled={busy} onClick={open}>
            Open review folder…
          </button>
        )}
      </header>
      {error && <p role="alert">{error}</p>}
      {summary ? (
        <Previewing key={summary.Session} api={api} summary={summary} />
      ) : (
        <main className="empty">
          <h2>Browse an existing analysis</h2>
          <p role="status">
            {busy
              ? 'Opening review…'
              : 'Choose the review folder containing names.json. Source files are opened only for a preview, and never changed.'}
          </p>
        </main>
      )}
    </>
  )
}

function Previewing(props: { api: Adapter; summary: Summary }) {
  return (
    <AsIGo value={useState(false)}>
      <Workspace {...props} />
    </AsIGo>
  )
}

function Workspace({ api, summary: s }: { api: Adapter; summary: Summary }) {
  const [trip, go] = useState<Trip>(() => ({ view: 'overview', slots: slots(), steps: [] }))
  const { view } = trip
  const seen = useRef(new Set<View>())
  seen.current.add(view)
  const main = useRef<HTMLElement>(null)
  // The control that led to each step, for the way back. Nav buttons keep the focus.
  const used = useRef<(Element | null)[]>([])
  const aim = useRef<Element | 'title'>(undefined)
  const counted = useLoad('overview', () => api.overview(s.Session))

  function jump(to: View, patch?: Patch[keyof Patch]) {
    used.current = [...used.current, document.activeElement].slice(-trip.steps.length - 1)
    aim.current = 'title'
    go(visit(trip, to, patch))
  }
  function back() {
    if (!trip.steps.length) return
    aim.current = used.current.pop() ?? 'title'
    go(leave(trip))
  }
  useEffect(() => {
    const to = aim.current
    aim.current = undefined
    if (!to) return
    if (to !== 'title' && to.isConnected) (to as HTMLElement).focus()
    if (to === 'title' || document.activeElement !== to) main.current!.querySelector<HTMLElement>('.view:not([hidden]) .title')?.focus()
  }, [trip])
  const before = trip.steps.at(-1)?.view
  const shown = <K extends keyof Slots>(k: K) => ({
    api,
    session: s.Session,
    on: view === k,
    slot: trip.slots[k],
    change: (slot: Slots[K]) => go((t) => ({ ...t, slots: { ...t.slots, [k]: slot } })),
    jump,
  })
  // Views stay once they were seen, so that each is found again as it was left.
  const Seen = ({ is, children }: { is: View; children: ReactNode }) =>
    seen.current.has(is) ? (
      <div className="view" hidden={view !== is}>
        {children}
      </div>
    ) : null
  return (
    <main
      ref={main}
      onKeyDown={(e) => {
        if (e.altKey && e.key === 'ArrowLeft') {
          e.preventDefault()
          back()
        }
      }}
    >
      <section className="summary" aria-label="Analysis summary">
        <b>Reported source</b>{' '}
        <bdi>{s.Roots?.map(safe).join(' · ') || 'Unavailable in this report'}</bdi>
        <div>
          Stored job state {safe(s.State || 'unknown')} · Analysis {s.Complete ? 'complete' : 'incomplete'}
        </div>
      </section>
      <nav aria-label="Views">
        {(Object.keys(views) as View[]).map((x) => (
          <button
            key={x}
            aria-current={view === x ? 'page' : undefined}
            onClick={(e) => {
              if (x === view) return
              used.current = [...used.current, e.currentTarget].slice(-trip.steps.length - 1)
              go(visit(trip, x))
            }}
          >
            {views[x]}
          </button>
        ))}
        {before && (
          <button className="back" onClick={back} aria-keyshortcuts="Alt+ArrowLeft">
            Back to {views[before]}
          </button>
        )}
      </nav>
      {Seen({ is: 'overview', children: <Overview summary={s} counts={counted.value} failed={counted.failed} jump={jump} /> })}
      {Seen({ is: 'files', children: <Files {...shown('files')} overview={counted.value} /> })}
      {Seen({ is: 'duplicates', children: <Duplicates {...shown('duplicates')} /> })}
      {Seen({ is: 'versions', children: <Versions {...shown('versions')} overview={counted.value} /> })}
      {Seen({ is: 'collections', children: <Collections {...shown('collections')} overview={counted.value} /> })}
    </main>
  )
}
