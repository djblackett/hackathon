import { useEffect, useId, useLayoutEffect, useRef, useState } from 'react'
import { Latest, pageOf } from './state.ts'
import { trace } from './trace.ts'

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
  return (
    <div className="pager" role="group" aria-label={'Pages of ' + what}>
      <button aria-disabled={first} onClick={() => first || move(Math.max(0, offset - size))}>
        Previous
      </button>
      <button aria-disabled={last} onClick={() => last || move(offset + size)}>
        Next
      </button>
      {total > size && (
        <>
          <label>
            Go to{' '}
            <input
              inputMode="numeric"
              aria-describedby={hint}
              value={wanted}
              maxLength={9}
              size={7}
              onChange={(e) => want(e.target.value.replace(/\D/g, ''))}
              onKeyDown={(e) => e.key === 'Enter' && jump()}
            />
          </label>
          <span id={hint}>of {total}</span>
          <button onClick={jump}>Go</button>
        </>
      )}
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

export function Header({
  title,
  width,
  sorted,
  sort,
}: {
  title: string
  width: number
  sorted?: 'ascending' | 'descending'
  sort?: () => void
}) {
  const [size, resize] = useState(width)
  const adjust = (value: number) => resize(Math.min(900, Math.max(100, value)))
  return (
    <th scope="col" style={{ width: size }} aria-sort={sorted}>
      {sort ? (
        <button onClick={sort}>
          {title} {sorted && <span aria-hidden="true">{sorted === 'descending' ? '↓' : '↑'}</span>}
        </button>
      ) : (
        title
      )}
      <span
        role="separator"
        aria-label={'Resize ' + title}
        aria-orientation="vertical"
        tabIndex={0}
        aria-valuenow={Math.round(size)}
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
