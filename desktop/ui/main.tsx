import { useEffect, useRef, useState, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { Details } from './details.tsx'
import { arrows, Header, Pager, useLoad } from './parts.tsx'
import { filters, initial, pageSize, place, query, safe, size } from './state.ts'
import type { Adapter, Page, Place, Summary } from './state.ts'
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
        <Workspace key={summary.Session} api={api} summary={summary} />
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

function Workspace({ api, summary: s }: { api: Adapter; summary: Summary }) {
  const [view, show] = useState<'files' | 'duplicates'>('files')
  const [visited, visit] = useState(false)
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
      <nav aria-label="Views">
        {(['files', 'duplicates'] as const).map((x) => (
          <button
            key={x}
            aria-current={view === x ? 'page' : undefined}
            onClick={() => {
              show(x)
              if (x === 'duplicates') visit(true)
            }}
          >
            {x === 'files' ? 'Files' : 'Exact duplicates'}
          </button>
        ))}
      </nav>
      {/* Both stay, so that each is found again as it was left. */}
      <div className="view" hidden={view !== 'files'}>
        <Files api={api} session={s.Session} />
      </div>
      {visited && (
        <div className="view" hidden={view !== 'duplicates'}>
          <Duplicates api={api} session={s.Session} />
        </div>
      )}
    </main>
  )
}

const range = (p: Page<unknown>) => `${p.offset + 1}–${p.offset + (p.items?.length ?? 0)} of ${p.total}`

// A table of one page and the details of what was chosen in it.
function Explorer<T extends { id: string }>({
  api,
  session,
  name,
  headers,
  page,
  fresh,
  failed,
  row,
  first,
  choose,
  goal,
}: {
  api: Adapter
  session: number
  name: string
  headers: ReactNode
  page?: Page<T>
  fresh: boolean
  failed: boolean
  row: (x: T) => ReactNode[] // the first one is the label of the button
  first: (x: T) => string
  choose: (x: T) => Place
  goal: React.RefObject<number | undefined> // the row that gets the focus next
}) {
  const [trail, walk] = useState<Place[]>([])
  const scroller = useRef<HTMLDivElement>(null)
  const chosen = trail[0]?.id
  const buttons = () => scroller.current!.querySelectorAll<HTMLButtonElement>('tbody button')
  useEffect(() => {
    if (!page || !fresh) return
    scroller.current!.scrollTop = 0
    if (goal.current !== undefined) buttons()[goal.current]?.focus()
    goal.current = undefined
  }, [page, fresh, goal])
  return (
    <div className="panels">
      <div className="scroll" tabIndex={0} role="region" aria-label={name + ' list'} ref={scroller}>
        <table aria-label={name + ' on this page'} aria-busy={!fresh} aria-rowcount={page ? page.total + 1 : undefined}>
          <thead>
            <tr aria-rowindex={1}>{headers}</tr>
          </thead>
          <tbody>
            {!failed &&
              page?.items?.map((x, i) => {
                const [label, ...cells] = row(x)
                const on = chosen === x.id
                const open = () => walk([choose(x)])
                return (
                  <tr key={x.id} aria-rowindex={page.offset + i + 2} className={on ? 'selected' : ''} onClick={open}>
                    <td>
                      <button
                        aria-pressed={on}
                        title={first(x)}
                        onKeyDown={(e) => {
                          arrows(e, 'tr')
                          if (e.key === 'ArrowRight' && on) {
                            e.preventDefault()
                            e.currentTarget.closest('.panels')!.querySelector<HTMLElement>('aside')?.focus()
                          }
                        }}
                      >
                        {label}
                      </button>
                    </td>
                    {cells.map((c, n) => (
                      <td key={n}>{c}</td>
                    ))}
                  </tr>
                )
              })}
          </tbody>
        </table>
      </div>
      {trail.length > 0 && (
        <Details
          key={chosen}
          api={api}
          session={session}
          trail={trail}
          walk={walk}
          leave={() => {
            const at = page?.items?.findIndex((x) => x.id === chosen) ?? -1
            ;(at < 0 ? scroller.current! : buttons()[at]).focus()
          }}
        />
      )}
    </div>
  )
}

const fileColumns = [
  ['Original path', 'path', 290],
  ['Proposed filename', 'name', 215],
  ['Type', 'type', 105],
  ['Confidence', 'confidence', 130],
  ['Review & status', '', 175],
] as const

function Files({ api, session }: { api: Adapter; session: number }) {
  const [state, set] = useState(initial)
  const goal = useRef<number>(undefined)
  const asked = query(state)
  const { value: page, fresh, failed } = useLoad(
    JSON.stringify(asked),
    () => api.files(session, asked),
    state.text ? 100 : 0,
  )
  const change = (patch: Partial<typeof initial>) => set({ ...state, offset: 0, ...patch })
  return (
    <>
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
          {failed
            ? ''
            : !fresh || !page
              ? 'Loading files…'
              : page.total
                ? range(page)
                : state.text || state.filter !== 'All files'
                  ? 'No matches'
                  : 'Empty analysis'}
        </span>
        <Pager
          offset={state.offset}
          shown={page?.items?.length ?? 0}
          total={page?.total ?? 0}
          size={pageSize}
          what="files"
          fresh={fresh && !!page}
          move={(offset, row) => {
            goal.current = row
            set({ ...state, offset })
          }}
        />
      </div>
      {failed && <p role="alert">Cannot load files. Shorten the search or reopen the review.</p>}
      <Explorer
        {...{ api, session, page, fresh, failed, goal }}
        name="Files"
        headers={fileColumns.map(([title, sort, width]) => {
          const active = !!sort && state.sort === sort
          return (
            <Header
              key={title}
              title={title}
              width={width}
              sorted={active ? (state.descending ? 'descending' : 'ascending') : undefined}
              sort={
                sort
                  ? () => change({ sort: sort as typeof initial.sort, descending: active && !state.descending })
                  : undefined
              }
            />
          )
        })}
        first={(f) => safe(f.path)}
        choose={(f) => place('file', f.id, f.path || '[Missing path]')}
        row={(f) => [
          <bdi>{safe(f.path || '[Missing path]')}</bdi>,
          safe(f.proposed || '—') + (f.borrowed ? ' (borrowed)' : ''),
          safe(f.format || 'Unknown'),
          safe(f.confidence || f.level || '—'),
          [f.review, f.finding, f.damage && 'Damage', f.notRead && 'Incomplete', f.copies && 'Has copies']
            .filter((x): x is string => !!x)
            .map(safe)
            .join(' · '),
        ]}
      />
    </>
  )
}

const copyColumns = [
  ['One of the files', 300],
  ['Files', 100],
  ['One file', 110],
  ['All together', 120],
  ['All but one', 120],
  ['With own name', 130],
] as const

function Duplicates({ api, session }: { api: Adapter; session: number }) {
  const [offset, turn] = useState(0)
  const goal = useRef<number>(undefined)
  const { value: page, fresh, failed } = useLoad(String(offset), () =>
    api.duplicates(session, { offset, limit: pageSize }),
  )
  return (
    <>
      <div className="toolbar">
        <span>
          Groups with the same bytes, the largest first. Nothing here says that a file is needless.
        </span>
        <span role="status">
          {failed ? '' : !fresh || !page ? 'Loading groups…' : page.total ? range(page) + ' groups' : 'No equal files'}
        </span>
        <Pager
          offset={offset}
          shown={page?.items?.length ?? 0}
          total={page?.total ?? 0}
          size={pageSize}
          what="groups"
          fresh={fresh && !!page}
          move={(to, row) => {
            goal.current = row
            turn(to)
          }}
        />
      </div>
      {failed && <p role="alert">Cannot load the groups. Reopen the review.</p>}
      <Explorer
        {...{ api, session, page, fresh, failed, goal }}
        name="Groups"
        headers={copyColumns.map(([title, width]) => (
          <Header key={title} title={title} width={width} />
        ))}
        first={(g) => safe(g.path)}
        choose={(g) => place('copies', g.id, 'the group of equal files')}
        row={(g) => [
          <bdi>{safe(g.path)}</bdi>,
          g.files,
          size(g.bytes),
          size(g.total),
          size(g.extra),
          `${g.named} of ${g.files}`,
        ]}
      />
    </>
  )
}
