import { createContext, useContext, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Latest, pageOf, safe, where } from './state.ts'
import { useTaste } from './taste.tsx'
import { trace } from './trace.ts'
import type { View } from './state.ts'

// Loads something whenever key changes. An answer that comes after another
// question, or after its view is gone, is dropped. The last answer stays until
// the next one is there, and fresh says which of the two it is.
export function useLoad<T>(key: string, request: () => Promise<T>, wait = 0) {
  const [state, set] = useState<{ key: string; value?: T; failed?: boolean }>({ key: '' })
  const lane = useRef(new Latest()).current
  const latest = useRef(request)
  latest.current = request
  useEffect(() => {
    const ask = () =>
      lane.run(
        () => {
          trace.mark?.('dispatch')
          return latest.current()
        },
        (value) => {
          trace.mark?.('response')
          set({ key, value })
        },
        () => set({ key, failed: true }),
      )
    const timer = wait ? setTimeout(ask, wait) : undefined
    if (!wait) ask()
    return () => {
      clearTimeout(timer)
      lane.invalidate()
    }
  }, [key, lane, wait])
  useLayoutEffect(() => {
    if (state.value) trace.mark?.('commit')
  }, [state])
  const fresh = state.key === key
  return { value: state.value, fresh, failed: fresh && !!state.failed }
}

// The folders that were analysed, to tell paths from there.
export const Roots = createContext<string[] | null>(null)

// A file by its name, with the folder before it. The folder gives way first.
export function FileName({ path, plain }: { path: string; plain?: boolean }) {
  const { folder, name } = where(path, useContext(Roots))
  return (
    <bdi className="path">
      {!plain && folder && <span className="folder">{safe(folder)}</span>}
      <span className="name">{safe(name || '[Missing path]')}</span>
    </bdi>
  )
}

// ---- how sure something is. The bars repeat the word and never replace it.

const firm: Record<string, number> = { proven: 3, likely: 2, possible: 1, insufficient: 0 }
const sure: Record<string, number> = { high: 3, medium: 2, low: 1 }
const capital = (s: string) => s.charAt(0).toUpperCase() + s.slice(1)

function Bars({ n, round }: { n: number; round?: boolean }) {
  return (
    <span className={round ? 'bars round' : 'bars'} aria-hidden="true">
      {[1, 2, 3].map((i) => (
        <i key={i} className={i <= n ? 'on' : ''} />
      ))}
    </span>
  )
}

// Strength of a relation, in the word of the report.
export function Strength({ of, label }: { of?: string; label?: string }) {
  if (!of) return <>{label ?? '—'}</>
  return (
    <span className="gauge">
      {of in firm && <Bars n={firm[of]} />}
      {label && label + ' '}
      {capital(safe(of))}
    </span>
  )
}
// Confidence in a name. It is another measure than strength, so its marks are round.
export function Confidence({ of, long }: { of?: string; long?: boolean }) {
  if (!of) return <>—</>
  return (
    <span className="gauge">
      {of in sure && <Bars n={sure[of]} round />}
      {capital(safe(of))}
      {long && ' confidence'}
    </span>
  )
}

export function Chip({ tone, children, title }: { tone?: 'warn' | 'good' | 'bad' | 'person'; children: ReactNode; title?: string }) {
  return (
    <span className={'chip ' + (tone ?? '')} title={title}>
      {children}
    </span>
  )
}

// A part that is there for who wants it. Its content is made when it is opened.
// A place in the details keeps whether it was open.
export function Fold({ title, name, folds, open = false, children }: { title: ReactNode; name?: string; folds?: Record<string, boolean>; open?: boolean; children: ReactNode }) {
  const [on, set] = useState(folds?.[name ?? ''] ?? open)
  return (
    <details
      className="fold"
      open={on}
      onToggle={(e) => {
        const now = e.currentTarget.open
        set(now)
        if (name && folds) folds[name] = now
      }}
    >
      <summary>{title}</summary>
      {on && <div>{children}</div>}
    </details>
  )
}

// Moves through a long list by page, or straight to a result by its number.
// The buttons keep the focus while a page loads, so Enter can be pressed again.
export function Pager({
  offset,
  shown,
  total,
  size,
  what,
  fresh,
  move,
}: {
  offset: number
  shown: number
  total: number
  size: number
  what: string
  fresh: boolean
  move: (offset: number, row?: number) => void
}) {
  const [wanted, want] = useState('')
  const hint = useId()
  const end = offset + shown
  const first = !fresh || offset === 0
  const last = !fresh || end >= total
  function jump() {
    if (!wanted.trim()) return
    const to = pageOf(Number(wanted), total, size)
    want('')
    move(to.offset, to.row)
  }
  if (total <= size) return null
  return (
    <div className="pager" role="group" aria-label={'Pages of ' + what}>
      <button aria-label="Previous" title="Previous page" aria-disabled={first} onClick={() => first || move(Math.max(0, offset - size))}>
        ‹
      </button>
      <button aria-label="Next" title="Next page" aria-disabled={last} onClick={() => last || move(offset + size)}>
        ›
      </button>
      <label>
        Go to{' '}
        <input
          inputMode="numeric"
          aria-describedby={hint}
          value={wanted}
          maxLength={9}
          size={4}
          onChange={(e) => want(e.target.value.replace(/\D/g, ''))}
          onKeyDown={(e) => e.key === 'Enter' && jump()}
        />
      </label>
      <span id={hint} className="hide">
        of {total}
      </span>
      <button onClick={jump}>Go</button>
    </div>
  )
}

// Arrow keys move between the rows of a list or table.
export function arrows(e: React.KeyboardEvent<HTMLElement>, row: string) {
  const step = e.key === 'ArrowDown' ? 1 : e.key === 'ArrowUp' ? -1 : 0
  if (!step) return
  const here = e.currentTarget.closest(row)
  const next = step > 0 ? here?.nextElementSibling : here?.previousElementSibling
  e.preventDefault()
  next?.querySelector('button')?.focus()
}

const narrowest = 50
export function Header({ view, title, width, sorted, sort }: { view: View; title: string; width: number; sorted?: 'ascending' | 'descending'; sort?: () => void }) {
  const taste = useTaste()
  const size = taste.look.views?.[view]?.widths?.[title] ?? width
  const adjust = (value: number) =>
    taste.view(view, { widths: { ...taste.look.views?.[view]?.widths, [title]: Math.round(Math.min(900, Math.max(narrowest, value))) } })
  return (
    <th scope="col" style={{ width: size }} aria-sort={sorted}>
      {sort ? (
        <button onClick={sort}>
          {title}
          <span aria-hidden="true" className="arrow">
            {sorted ? (sorted === 'descending' ? '▼' : '▲') : ''}
          </span>
        </button>
      ) : (
        <span>{title}</span>
      )}
      <span
        role="separator"
        aria-label={'Resize ' + title}
        aria-orientation="vertical"
        tabIndex={0}
        aria-valuenow={size}
        aria-valuemin={narrowest}
        aria-valuemax={900}
        onKeyDown={(e) => {
          if (['ArrowRight', 'ArrowLeft'].includes(e.key)) {
            e.preventDefault()
            adjust(size + (e.key === 'ArrowRight' ? 20 : -20))
          }
        }}
        onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
        onPointerMove={(e) => {
          if (e.currentTarget.hasPointerCapture(e.pointerId)) adjust((e.clientX - e.currentTarget.parentElement!.getBoundingClientRect().left) / taste.look.zoom)
        }}
      />
    </th>
  )
}

// The line between the list and the details. Arrow keys move it, and Home goes
// back to the usual width.
export function Divider() {
  const { look, change } = useTaste()
  const to = (n: number) => change({ inspector: Math.round(Math.min(75, Math.max(25, n))) })
  return (
    <div
      className="divider"
      role="separator"
      aria-label="Resize details"
      aria-orientation="vertical"
      tabIndex={0}
      aria-valuenow={look.inspector}
      aria-valuemin={25}
      aria-valuemax={75}
      aria-valuetext={`Details take ${look.inspector} %`}
      onKeyDown={(e) => {
        const step = { ArrowLeft: 2, ArrowRight: -2, Home: 46 - look.inspector }[e.key]
        if (step === undefined || e.altKey) return
        e.preventDefault()
        to(look.inspector + step)
      }}
      onDoubleClick={() => to(46)}
      onPointerDown={(e) => e.currentTarget.setPointerCapture(e.pointerId)}
      onPointerMove={(e) => {
        if (!e.currentTarget.hasPointerCapture(e.pointerId)) return
        const box = e.currentTarget.parentElement!.getBoundingClientRect()
        to((100 * (box.right - e.clientX)) / box.width)
      }}
    />
  )
}
