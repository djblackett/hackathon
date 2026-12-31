import { useEffect, useRef, useState } from 'react'
import { createRoot } from 'react-dom/client'
import { filters, initial, Latest, pageSize, query, safe } from './state.ts'
import type { Adapter, Evidence, FileRow, Page, Summary } from './state.ts'
import { native } from './native'

const root = createRoot(document.getElementById('root')!)
native()
  .then((api) => root.render(<App api={api} />))
  .catch(() => {
    root.render(<p role="alert">Native connection failed. Restart File review.</p>)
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
        <Workspace api={api} summary={summary} />
      ) : (
        <main className="empty">
          <h2>Browse an existing analysis</h2>
          <p role="status">
            {busy
              ? 'Opening review…'
              : 'Choose the review folder containing names.json. Source files stay read-only.'}
          </p>
        </main>
      )}
    </>
  )
}

const columns = [
  ['Original path', 'path', 290],
  ['Proposed filename', 'name', 215],
  ['Type', 'type', 105],
  ['Confidence', 'confidence', 130],
  ['Review & status', '', 175],
] as const
function Header({
  title,
  sort,
  width,
  state,
  change,
}: {
  title: string
  sort: string
  width: number
  state: typeof initial
  change: (q: Partial<typeof initial>) => void
}) {
  const [size, resize] = useState<number>(width)
  const active = state.sort === sort
  const adjust = (value: number) => resize(Math.min(900, Math.max(100, value)))
  return (
    <th
      scope="col"
      style={{ width: size }}
      aria-sort={active ? (state.descending ? 'descending' : 'ascending') : undefined}
    >
      {sort ? (
        <button
          onClick={() =>
            change({ sort: sort as typeof initial.sort, descending: active && !state.descending })
          }
        >
          {title} {active && (state.descending ? '↓' : '↑')}
        </button>
      ) : (
        title
      )}
      <span
        role="separator"
        aria-label={'Resize ' + title}
        aria-orientation="vertical"
        tabIndex={0}
        aria-valuenow={size}
        aria-valuemin={100}
        aria-valuemax={900}
        onKeyDown={(e) => {
          if (['ArrowRight', 'ArrowLeft'].includes(e.key)) {
            e.preventDefault()
            adjust(size + (e.key === 'ArrowRight' ? 20 : -20))
          }
        }}
        onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
        onPointerMove={(e) => {
          if (e.currentTarget.hasPointerCapture(e.pointerId))
            adjust(e.clientX - e.currentTarget.parentElement!.getBoundingClientRect().left)
        }}
      />
    </th>
  )
}

function Workspace({ api, summary: s }: { api: Adapter; summary: Summary }) {
  const [state, set] = useState(initial)
  const [page, display] = useState<Page>()
  const [file, select] = useState<FileRow>()
  const [error, fail] = useState('')
  const lane = useRef(new Latest()).current
  const scroller = useRef<HTMLDivElement>(null)
  const table = useRef<HTMLTableElement>(null)
  const moveFocus = useRef(false)
  function change(patch: Partial<typeof initial>) {
    lane.invalidate()
    select(undefined)
    fail('')
    display(undefined)
    moveFocus.current = patch.offset !== undefined
    set({ ...state, offset: 0, ...patch })
  }
  useEffect(() => {
    const timer = setTimeout(
      () =>
        lane.run(
          () => api.files(s.Session, query(state)),
          display,
          () => fail('Cannot load files. Shorten the search or reopen the review.'),
        ),
      state.text ? 100 : 0,
    )
    return () => {
      clearTimeout(timer)
      lane.invalidate()
    }
  }, [state, s, api, lane])
  useEffect(() => {
    if (!page) return
    if (scroller.current) scroller.current.scrollTop = 0
    if (moveFocus.current) table.current?.querySelector<HTMLButtonElement>('tbody button')?.focus()
  }, [page])
  const end = page ? state.offset + (page.items?.length || 0) : 0
  return (
    <main>
      <section className="summary" aria-label="Analysis summary">
        <b>Reported source</b>{' '}
        <bdi>{s.Roots?.map(safe).join(' · ') || 'Unavailable in this report'}</bdi>
        <div>
          Stored job state {safe(s.State || 'unknown')} · Analysis {s.Complete ? 'complete' : 'incomplete'}{' '}
          {s.Warnings?.map(safe).join(' · ')}
        </div>
      </section>
      <div className="toolbar">
        <label>
          Search{' '}
          <input
            autoFocus
            type="search"
            aria-label="Search paths and proposed names"
            placeholder="Path or proposed name"
            maxLength={512}
            value={state.text}
            onChange={(e) => change({ text: e.target.value })}
          />
        </label>
        <label>
          Filter{' '}
          <select
            value={state.filter}
            onChange={(e) => change({ filter: e.target.value as typeof state.filter })}
          >
            {Object.keys(filters).map((x) => (
              <option key={x}>{x}</option>
            ))}
          </select>
        </label>
        <span role="status">
          {page
            ? page.total
              ? state.offset + 1 + '–' + end + ' of ' + page.total
              : state.text || state.filter !== 'All files'
                ? 'No matches'
                : 'Empty analysis'
            : error
              ? ''
              : 'Loading files…'}
        </span>
        <button
          disabled={!page || !state.offset}
          onClick={() => change({ offset: state.offset - pageSize })}
        >
          Previous
        </button>
        <button disabled={!page || end >= page.total} onClick={() => change({ offset: end })}>
          Next
        </button>
      </div>
      {error && <p role="alert">{error}</p>}
      <div className="panels">
        <div className="scroll" tabIndex={0} role="region" aria-label="File list" ref={scroller}>
          <table ref={table} aria-label="Files on this page" aria-busy={!page && !error}>
            <thead>
              <tr>
                {columns.map(([title, sort, width]) => (
                  <Header key={title} {...{ title, sort, width, state, change }} />
                ))}
              </tr>
            </thead>
            <tbody>
              {page?.items?.map((row) => (
                <tr
                  key={row.id}
                  className={file === row ? 'selected' : ''}
                  onClick={() => select(row)}
                >
                  <td>
                    <button
                      aria-pressed={file === row}
                      aria-controls={file === row ? 'evidence' : undefined}
                      onKeyDown={(e) => {
                        if (e.key === 'ArrowRight' && file === row) {
                          e.preventDefault()
                          document.getElementById('evidence')?.focus()
                          return
                        }
                        const delta = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
                        if (delta) {
                          e.preventDefault()
                          const tr = e.currentTarget.closest('tr')!
                          const next =
                            delta === 1 ? tr.nextElementSibling : tr.previousElementSibling
                          next?.querySelector('button')?.focus()
                        }
                      }}
                    >
                      <bdi>{safe(row.path || '[Missing path]')}</bdi>
                    </button>
                  </td>
                  <td>{safe(row.proposed || '—')}</td>
                  <td>{safe(row.format || 'Unknown')}</td>
                  <td>{safe(row.confidence || row.level || '—')}</td>
                  <td>
                    {[row.review, row.finding, row.damage && 'Damage', row.notRead && 'Incomplete']
                      .filter((x): x is string => !!x)
                      .map(safe)
                      .join(' · ')}
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
        {file && <Inspector key={file.id} file={file} api={api} session={s.Session} />}
      </div>
    </main>
  )
}

function Inspector({ file: f, api, session }: { file: FileRow; api: Adapter; session: number }) {
  const [detail, show] = useState<Evidence>()
  const [error, fail] = useState(false)
  useEffect(() => {
    const lane = new Latest()
    lane.run(
      () => api.inspect(session, f.id),
      show,
      () => fail(true),
    )
    return () => lane.invalidate()
  }, [api, session, f])
  const fields = {
    'Proposed name': f.proposed,
    'Detected format': f.format || 'Unknown',
    Category: f.type,
    Bytes: String(f.bytes),
    'Other copies': String(f.copies || 0),
    Level: f.level,
    Confidence: f.confidence,
    Basis: f.borrowed ? 'Related file' : f.basis,
    Review: f.review,
    Finding: f.finding,
    Damage: f.damage,
    'Incomplete reading': f.notRead,
    Reason: detail?.Why,
    Check: detail?.Check,
    'No proposal': detail?.Abstain,
    Support: detail?.Support?.join(' · '),
    Conflicts: detail?.Conflicts?.join(' · '),
    Unverified: detail?.Unverified?.join(' · '),
  }
  return (
    <aside
      id="evidence"
      tabIndex={0}
      aria-label="File evidence"
      onKeyDown={(e) => {
        if (e.key === 'ArrowLeft' || e.key === 'Escape') {
          e.preventDefault()
          document.querySelector<HTMLButtonElement>('tbody button[aria-pressed="true"]')?.focus()
        }
      }}
    >
      <h2>
        <bdi>{safe(f.path || '[Missing path]')}</bdi>
      </h2>
      <div role="status">
        {error
          ? 'Report changed or unreadable. Reopen this review.'
          : detail
            ? 'Evidence loaded'
            : 'Loading evidence…'}
      </div>
      <dl>
        {Object.entries(fields).map(
          ([label, value]) =>
            value && (
              <div key={label}>
                <dt>{label}</dt>
                <dd>{safe(value)}</dd>
              </div>
            ),
        )}
      </dl>
    </aside>
  )
}
