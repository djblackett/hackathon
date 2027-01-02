import { useEffect, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { createRoot } from 'react-dom/client'
import { Collections, Duplicates, Files, Versions } from './lists.tsx'
import { StartPage } from './home.tsx'
import { far, standing, words } from './job.ts'
import { Overview } from './overview.tsx'
import { Roots, useLoad } from './parts.tsx'
import { AsIGo } from './preview.tsx'
import { Before, Setup } from './setup.tsx'
import { leave, reordered, safe, short, slots, starting, views, visit, zoom } from './state.ts'
import type { Adapter, Desk, Home, Interface, Patch, Progress, Selection, Settings, Slots, Summary, Trip, View } from './state.ts'
import { SettingsDialog, Tasteful, useTaste } from './taste.tsx'
import { Closing, Resume, Work, type Start as Begin } from './work.tsx'
import { native } from './native'

const root = createRoot(document.getElementById('root')!)
native()
  .then((api) => root.render(<Start api={api} />))
  .catch(() => {
    root.render(<p role="alert">Native connection failed. Restart File review.</p>)
  })

// Asks once for what the window starts with. Without an answer it still starts.
function Start({ api }: { api: Adapter }) {
  const [home, set] = useState<Home | null>()
  const [error, setError] = useState('')
  useEffect(() => {
    api.desk.home().then(set, () => set(null))
  }, [api])
  if (home === undefined) return null
  return (
    <Tasteful desk={api.desk} first={home?.Interface ?? usual} trouble={() => setError('Interface settings could not be saved. They apply until the window closes.')}>
      <App api={api} home={home} notice={error} />
    </Tasteful>
  )
}
const usual: Interface = { appearance: 'system', zoom: 1, inspector: 46, views: {} }

type Screen = { at: 'home' | 'setup' | 'before' | 'work' | 'review' } | { at: 'resume'; id: number }

// Follows an analysis. Only the newest question counts, and only an answer about
// the job that is followed, so a late one can't change another.
function useJob(desk: Desk, near: boolean) {
  const [p, set] = useState<Progress>()
  const [lost, lose] = useState(false)
  const id = p?.Job ?? 0
  const over = p?.Over ?? true
  useEffect(() => {
    if (!id || over) return
    let on = true
    let failures = 0
    let timer: ReturnType<typeof setTimeout>
    const ask = async () => {
      try {
        const x = await desk.progress(id)
        if (!on || x.Job !== id) return
        failures = 0
        lose(false)
        set(x)
      } catch {
        if (!on) return
        lose(++failures > 2)
      }
      // The next question waits for this answer, so none pile up.
      timer = setTimeout(ask, near ? 300 : 1000)
    }
    timer = setTimeout(ask, near ? 100 : 1000)
    return () => {
      on = false
      clearTimeout(timer)
    }
  }, [id, over, near, desk])
  return { p, set, lost }
}

function App({ api, home, notice }: { api: Adapter; home: Home | null; notice: string }) {
  const { desk } = api
  const { look, change } = useTaste()
  const [asking, ask] = useState(false) // for the settings
  const [screen, go] = useState<Screen>({ at: 'home' })
  const [summary, show] = useState<Summary | null>(null)
  const [start, startAt] = useState<Begin>()
  const [selection, select] = useState<Selection>()
  const [settings, set] = useState<Settings | undefined>(home?.Settings)
  const [busy, setBusy] = useState(false)
  const [error, setError] = useState('')
  const { p: job, set: follow, lost } = useJob(desk, screen.at === 'work')
  const first = useRef(true)
  useEffect(() => {
    if (!home) setError('The program does not answer. Restart File review.')
    if (home?.Job) desk.progress(home.Job).then(follow, () => {}) // the page was loaded again
  }, [])
  // Wails turns the keys of the browser off, and with them those for larger text.
  useEffect(() => {
    const press = (e: KeyboardEvent) => {
      const to = (e.ctrlKey || e.metaKey) && !e.altKey ? zoom(look.zoom, e.key) : undefined
      if (to === undefined) return
      e.preventDefault()
      change({ zoom: to })
    }
    document.addEventListener('keydown', press)
    return () => document.removeEventListener('keydown', press)
  })
  // Each screen begins at its heading. The review moves the focus itself.
  useEffect(() => {
    if (!first.current) document.querySelector<HTMLElement>(screen.at === 'review' ? '.review .view:not([hidden]) .title' : 'main .title')?.focus()
    first.current = false
  }, [screen.at])

  async function wait<T>(ask: () => Promise<T>, then: (x: T) => void, say = words) {
    setBusy(true)
    setError('')
    try {
      then(await ask())
    } catch (reason) {
      setError(say(reason))
    } finally {
      setBusy(false)
    }
  }
  const to = (next: Screen) => {
    setError('')
    go(next)
  }
  const see = (x: Summary | null, at?: Begin) => {
    if (!x) return
    show(x)
    startAt(at)
    to({ at: 'review' })
  }
  const choose = (ask: () => Promise<Selection | null>) => wait(ask, (x) => x && select(x))
  const open = () => wait(api.open, see, refused)
  const close = () =>
    wait(
      async () => {
        show(null)
        go({ at: 'home' })
        await api.close()
      },
      () => {},
      () => 'Could not close the review. Restart File review.',
    )
  const began = (x: Progress) => {
    follow(x)
    to({ at: 'work' })
  }
  const again = (id: number) =>
    wait(
      () => desk.sameFolders(id),
      (x) => {
        if (!x) return
        select(x)
        to({ at: 'setup' })
      },
    )
  // The results of a finished analysis open by themselves, unless a person looks
  // at others.
  const offered = useRef(0)
  useEffect(() => {
    if (!job?.Results || offered.current === job.Job || summary || busy || screen.at !== 'work') return
    offered.current = job.Job
    wait(() => desk.results(job.Job), show)
  })
  const leaveTo = { home: () => to({ at: 'home' }), work: () => to({ at: 'work' }) }
  return (
    <>
      <header>
        <h1>File review</h1>
        <span className="of">{summary && screen.at === 'review' && <bdi title={summary.Roots?.map(safe).join('\n')}>{summary.Roots?.map((r) => safe(short(r))).join(', ')}</bdi>}</span>
        <div className="does">
          {job && screen.at !== 'work' && (
            <button onClick={leaveTo.work}>
              {job.Over ? standing(job) : `${standing(job)}${far(job) ? ': ' + far(job) : ''}`}
            </button>
          )}
          {screen.at !== 'home' && <button onClick={leaveTo.home}>Start page</button>}
          {summary && screen.at !== 'review' && <button onClick={() => to({ at: 'review' })}>Back to results</button>}
          {summary && screen.at === 'review' && <button onClick={close}>Close review</button>}
          <button aria-haspopup="dialog" onClick={() => ask(true)}>
            Settings
          </button>
        </div>
      </header>
      {asking && <SettingsDialog api={api} close={() => ask(false)} />}
      {notice && <p role="alert">{notice}</p>}
      {error && <p role="alert">{error}</p>}
      {busy && screen.at === 'home' && <p role="status">Opening…</p>}
      {screen.at === 'home' && (
        <StartPage
          desk={desk}
          job={job}
          busy={busy}
          act={{
            choose: () =>
              wait(
                () => desk.chooseSource(false),
                (x) => {
                  if (!x) return
                  select(x)
                  to({ at: 'setup' })
                },
              ),
            demo: home?.Demo
              ? () =>
                  wait(desk.chooseDemo, (x) => {
                    if (!x) return
                    select(x)
                    to({ at: 'setup' })
                  })
              : undefined,
            open,
            known: (r, part) => wait(() => desk.openKnown(r.ID, part), see, refused),
            again: (r) => again(r.ID),
          }}
          to={{ job: leaveTo.work, resume: (id) => to({ at: 'resume', id }) }}
        />
      )}
      {screen.at === 'setup' && selection && settings && (
        <Setup desk={desk} selection={selection} choose={choose} settings={settings} set={set} back={leaveTo.home} next={() => to({ at: 'before' })} />
      )}
      {screen.at === 'before' && settings && (
        <Before desk={desk} settings={settings} busy={busy} back={() => to({ at: 'setup' })} begin={(trusted) => wait(() => desk.begin(settings, trusted), began)} />
      )}
      {screen.at === 'resume' && (
        <Resume
          desk={desk}
          id={screen.id}
          busy={busy}
          back={leaveTo.home}
          goOn={(trusted) =>
            wait(async () => {
              // What is open may be the folder that is worked in.
              if (summary) {
                show(null)
                await api.close()
              }
              return desk.goOn(screen.id, trusted)
            }, began)
          }
          again={() => again(screen.id)}
        />
      )}
      {screen.at === 'work' && job && (
        <Work
          api={api}
          p={job}
          lost={lost}
          summary={summary}
          busy={busy}
          show={(at) => see(summary, at)}
          results={() => wait(() => desk.results(job.Job), see, refused)}
          home={leaveTo.home}
          resume={() => to({ at: 'resume', id: job.Known })}
        />
      )}
      {summary && (
        <Roots value={summary.Roots}>
          <div className="review" hidden={screen.at !== 'review'}>
            <Previewing key={summary.Session} api={api} summary={summary} start={start} />
          </div>
        </Roots>
      )}
      {job && <Closing p={job} answer={(stop) => desk.answerClosing(stop).catch(() => setError('The program does not answer. Close the window again.'))} />}
    </>
  )
}

// Only known kinds of errors are shown. Others can include private paths.
function refused(reason: unknown) {
  const message = String(reason)
  if (message.includes('job.json')) return 'Unsupported or corrupt job.json. Choose a compatible review.'
  if (message.includes('selection failed')) return 'Cannot access the folder picker. Check permissions.'
  return 'Choose a readable review folder with a supported names.json and valid companion reports. Links and analysis plans are refused.'
}

function Previewing(props: { api: Adapter; summary: Summary; start?: Begin }) {
  return (
    <AsIGo value={useState(false)}>
      <Workspace {...props} />
    </AsIGo>
  )
}

function Workspace({ api, summary: s, start }: { api: Adapter; summary: Summary; start?: Begin }) {
  const { look, resets } = useTaste()
  const starts = starting(look)
  const [trip, go] = useState<Trip>(() => ({ view: 'overview', slots: slots(starts), steps: [] }))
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
    go(visit(trip, to, patch, starts))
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
  // The usual settings are also the usual order of every list.
  useEffect(() => {
    if (resets) go((t) => ({ ...t, slots: reordered(t.slots, starts) }))
  }, [resets])
  // The end of an analysis leads straight to one of its lists.
  // Before it is drawn, or the last list would show for a moment.
  useLayoutEffect(() => {
    if (start) jump(start.view, start.patch)
  }, [start])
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
      {s.Partial && (
        <p className="warn partial">This analysis did not finish. Only what was read before it ended is here, without relations, versions or collections.</p>
      )}
      <nav aria-label="Views">
        {(Object.keys(views) as View[]).map((x) => (
          <button
            key={x}
            aria-current={view === x ? 'page' : undefined}
            onClick={(e) => {
              if (x === view) return
              used.current = [...used.current, e.currentTarget].slice(-trip.steps.length - 1)
              go(visit(trip, x, undefined, starts))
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
