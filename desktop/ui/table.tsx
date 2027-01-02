import { useEffect, useRef, type ReactNode } from 'react'
import { Details } from './details.tsx'
import { arrows, Divider, Fold, Header, Pager } from './parts.tsx'
import { count, pageSize, range } from './state.ts'
import { useTaste } from './taste.tsx'
import type { Adapter, Page, Patch, Place, Slot, Sort, View } from './state.ts'

// What every view gets. Change replaces what was left in it.
export interface Shown<Q> {
  api: Adapter
  session: number
  on: boolean // the view can be seen
  slot: Slot<Q>
  change: (slot: Slot<Q>) => void
  jump: (view: View, patch?: Patch[keyof Patch]) => void
}

// The line above a table: what it is, how to narrow it, how much there is.
export function Toolbar<Q extends { offset: number }>({
  title,
  about,
  page,
  fresh,
  failed,
  what,
  none,
  slot,
  change,
  goal,
  children,
}: Pick<Shown<Q>, 'slot' | 'change'> & {
  title: string
  about?: ReactNode
  page?: Page<unknown>
  fresh: boolean
  failed: boolean
  what: string
  none: string
  goal: React.RefObject<number | undefined>
  children?: ReactNode
}) {
  return (
    <div className="toolbar">
      <h2 tabIndex={-1} className="title">
        {title}
      </h2>
      <span role="status">
        {failed ? '' : !fresh || !page ? `Loading ${what}…` : page.total ? range(page) + (what === 'files' ? '' : ' ' + what) : none}
      </span>
      {children}
      {about && <Fold title="About this list">{about}</Fold>}
      <Pager
        offset={slot.q.offset}
        shown={page?.items?.length ?? 0}
        total={page?.total ?? 0}
        size={pageSize}
        what={what}
        fresh={fresh && !!page}
        move={(offset, row) => {
          goal.current = row
          change({ ...slot, q: { ...slot.q, offset } })
        }}
      />
    </div>
  )
}

export function Search({ value, label, hint, change, first }: { value: string; label: string; hint: string; change: (text: string) => void; first?: boolean }) {
  return (
    <label>
      Search{' '}
      <input
        autoFocus={first}
        type="search"
        aria-label={label}
        placeholder={hint}
        maxLength={512}
        value={value}
        onChange={(e) => change(e.target.value)}
      />
    </label>
  )
}

export function Choose({ label, value, options, change }: { label: string; value: string; options: ReactNode; change: (value: string) => void }) {
  return (
    <label>
      {label}{' '}
      <select value={value} onChange={(e) => change(e.target.value)}>
        {options}
      </select>
    </label>
  )
}

export type Column = readonly [title: string, sort: string, width: number]
// What a person wants to see first in these is at their upper end.
const upper = ['strength', 'size', 'files', 'total', 'extra', 'confidence', 'doubts', 'conflicts', 'review', 'order', 'decision']

// The heads of a table. An order that was chosen is kept for the next time.
export function Headers({ view, columns, q, set }: { view: View; columns: readonly Column[]; q: { sort: Sort; descending: boolean }; set: (by: { sort: Sort; descending: boolean }) => void }) {
  const taste = useTaste()
  return columns.map(([title, by, width]) => {
    const active = !!by && q.sort === by
    return (
      <Header
        key={title}
        view={view}
        title={title}
        width={width}
        sorted={active ? (q.descending ? 'descending' : 'ascending') : undefined}
        sort={
          by
            ? () => {
                const next = { sort: by as Sort, descending: active ? !q.descending : upper.includes(by) }
                set(next)
                taste.view(view, next)
              }
            : undefined
        }
      />
    )
  })
}
export const sorted = (columns: readonly Column[], q: { sort: string; descending: boolean }) => {
  const by = columns.find(([, sort]) => sort === q.sort)?.[0]
  return by ? `Sorted by ${by.toLowerCase()}, ${q.descending ? 'descending' : 'ascending'}` : ''
}

// A table of one page and the details of what was chosen in it.
export function Explorer<T extends { id: string }, Q>({
  api,
  session,
  on: seen,
  slot,
  change,
  jump,
  name,
  headers,
  page,
  fresh,
  failed,
  row,
  first,
  label: called,
  choose,
  goal,
  order,
}: Shown<Q> & {
  name: string
  order: string // told when it changes
  headers: ReactNode
  page?: Page<T>
  fresh: boolean
  failed: boolean
  row: (x: T) => ReactNode[] // the first one is the label of the button
  first: (x: T) => string // in full, for who points at it
  label?: (x: T) => string
  choose: (x: T) => Place
  goal: React.RefObject<number | undefined> // the row that gets the focus next
}) {
  const { trail } = slot
  const walk = (trail: Place[]) => change({ ...slot, trail })
  const scroller = useRef<HTMLDivElement>(null)
  const now = useRef(slot)
  now.current = slot
  const chosen = trail[0]?.id
  const buttons = () => scroller.current!.querySelectorAll<HTMLButtonElement>('tbody button')
  // A hidden table cannot be scrolled, so its place is found when it is shown.
  const drawn = useRef<Page<T>>(undefined)
  useEffect(() => {
    if (!page || !fresh || !seen) return
    scroller.current!.scrollTop = now.current.keep || drawn.current === page ? now.current.top : 0
    drawn.current = page
    now.current.keep = false
    if (goal.current !== undefined) buttons()[goal.current]?.focus()
    goal.current = undefined
  }, [page, fresh, goal, seen])
  const told = useRef(order)
  return (
    <div className="panels">
      <span aria-live="polite" className="hide">
        {told.current === order ? '' : order}
      </span>
      <div
        className="scroll"
        tabIndex={0}
        role="region"
        aria-label={name + ' list'}
        ref={scroller}
        onScroll={(e) => {
          if (seen && !now.current.keep) now.current.top = e.currentTarget.scrollTop
        }}
      >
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
                        aria-label={called?.(x)}
                        onKeyDown={(e) => {
                          arrows(e, 'tr')
                          if (e.key === 'ArrowRight' && !e.altKey && on) {
                            e.preventDefault()
                            e.currentTarget.closest('.panels')!.querySelector<HTMLElement>('aside')?.focus()
                          }
                        }}
                      >
                        {label}
                      </button>
                    </td>
                    {cells.map((c, n) => (
                      <td key={n}>{typeof c === 'number' ? count(c) : c}</td>
                    ))}
                  </tr>
                )
              })}
          </tbody>
        </table>
      </div>
      {trail.length > 0 && (
        <>
          <Divider />
          <Details
            key={chosen}
            api={api}
            session={session}
            trail={trail}
            walk={walk}
            jump={jump}
            leave={(shut) => {
              const at = page?.items?.findIndex((x) => x.id === chosen) ?? -1
              ;(at < 0 ? scroller.current! : buttons()[at]).focus()
              if (shut) walk([])
            }}
          />
        </>
      )}
    </div>
  )
}
