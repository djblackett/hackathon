import { useRef } from 'react'
import { useLoad } from './parts.tsx'
import {
  collectionQuery,
  count,
  doubts,
  elsewhere,
  familyQuery,
  filters,
  initial,
  initialCollections,
  initialVersions,
  kinds,
  orders,
  own,
  pageSize,
  place,
  query,
  safe,
  short,
  size,
} from './state.ts'
import type { Filter, Overview } from './state.ts'
import { Choose, Explorer, headers, Search, Toolbar, type Column, type Shown } from './table.tsx'

const fileColumns: Column[] = [
  ['Original path', 'path', 290],
  ['Proposed filename', 'name', 215],
  ['Type', 'type', 105],
  ['Confidence', 'confidence', 130],
  ['Review & status', '', 175],
]

// Typing waits a moment for further letters. Everything else is asked at once.
const typing = 100

export function Files(s: Shown<typeof initial> & { overview?: Overview }) {
  const { api, session, slot, change, overview } = s
  const q = slot.q
  const goal = useRef<number>(undefined)
  const asked = query(q)
  const { value: page, fresh, failed } = useLoad(JSON.stringify(asked), () => api.files(session, asked), q.text ? typing : 0)
  const set = (patch: Partial<typeof initial>) => change({ ...slot, q: { ...q, offset: 0, ...patch } })
  const group = (x: Filter): string => (filters[x] as { group?: string }).group ?? ''
  // A choice without the report that answers it is left out.
  const offered = (Object.keys(filters) as Filter[]).filter((x) => {
    const f = filters[x]
    return !('needs' in f) || !overview || overview[f.needs as 'related' | 'collections']
  })
  const groups = [...new Set(offered.map(group))]
  return (
    <>
      <Toolbar
        {...{ slot, change, page, fresh, failed, goal }}
        title="Files"
        what="files"
        none={q.text || q.only || q.filter !== 'All files' ? 'No matches' : 'Empty analysis'}
      >
        <Search first value={q.text} label="Search paths and proposed names" hint="Path or proposed name" change={(text) => set({ text })} />
        <Choose
          label="Filter"
          value={q.filter}
          change={(x) => set({ filter: x as Filter })}
          options={groups.map((g) => {
            const some = offered.filter((x) => group(x) === g).map((x) => <option key={x}>{x}</option>)
            return g ? (
              <optgroup key={g} label={g}>
                {some}
              </optgroup>
            ) : (
              some
            )
          })}
        />
        {q.only && (
          <span className="only">
            Only {q.only.label}{' '}
            <button
              aria-label={`Show all files and not only ${q.only.label}`}
              onClick={(e) => {
                e.currentTarget.closest('.view')!.querySelector<HTMLElement>('input')!.focus()
                set({ only: undefined })
              }}
            >
              Show all
            </button>
          </span>
        )}
      </Toolbar>
      {failed && <p role="alert">Cannot load files. Shorten the search or reopen the review.</p>}
      <Explorer
        {...s}
        {...{ page, fresh, failed, goal }}
        name="Files"
        headers={headers(fileColumns, q, (sort, descending) => set({ sort: sort as typeof q.sort, descending }))}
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

const copyColumns: Column[] = [
  ['One of the files', '', 300],
  ['Files', '', 100],
  ['One file', '', 110],
  ['All together', '', 120],
  ['All but one', '', 120],
  ['With own name', '', 130],
]

export function Duplicates(s: Shown<{ offset: number }>) {
  const { api, session, slot, change } = s
  const goal = useRef<number>(undefined)
  const offset = slot.q.offset
  const { value: page, fresh, failed } = useLoad(String(offset), () => api.duplicates(session, { offset, limit: pageSize }))
  return (
    <>
      <Toolbar
        {...{ slot, change, page, fresh, failed, goal }}
        title="Exact duplicates"
        about="Groups with the same bytes, the largest first. Nothing here says that a file is needless."
        what="groups"
        none="No equal files"
      />
      {failed && <p role="alert">Cannot load the groups. Reopen the review.</p>}
      <Explorer
        {...s}
        {...{ page, fresh, failed, goal }}
        name="Groups"
        headers={headers(copyColumns, {}, () => {})}
        first={(g) => safe(g.path)}
        choose={(g) => place('copies', g.id, 'the group of equal files')}
        row={(g) => [<bdi>{safe(g.path)}</bdi>, g.files, size(g.bytes), size(g.total), size(g.extra), `${g.named} of ${g.files}`]}
      />
    </>
  )
}

const familyColumns: Column[] = [
  ['Title or proposed name', 'name', 260],
  ['Others were compared with', 'path', 300],
  ['Documents', 'files', 135],
  ['Stated order', '', 130],
  ['Conflicts', '', 120],
]
export const orderWords: Record<string, string> = { complete: 'Complete', partial: 'For some', none: 'None' }

export function Versions(s: Shown<typeof initialVersions> & { overview?: Overview }) {
  const { api, session, slot, change, overview } = s
  const q = slot.q
  const goal = useRef<number>(undefined)
  const asked = familyQuery(q)
  const { value: page, fresh, failed } = useLoad(JSON.stringify(asked), () => api.families(session, asked), q.text ? typing : 0)
  const set = (patch: Partial<typeof initialVersions>) => change({ ...slot, q: { ...q, offset: 0, ...patch } })
  const missing = overview && !overview.related
  return (
    <>
      <Toolbar
        {...{ slot, change, page, fresh, failed, goal }}
        title="Versions"
        about="Documents that may be versions of one another. Their order comes only from what they state, never from file dates or names."
        what="families"
        none={missing ? 'This review holds no report about relations' : q.text || q.filter !== 'All families' ? 'No matches' : 'No families were found'}
      >
        <Search value={q.text} label="Search families by title, path or proposed name of a member" hint="Title, path or name" change={(text) => set({ text })} />
        <Choose label="Order" value={q.filter} change={(x) => set({ filter: x as typeof q.filter })} options={Object.keys(orders).map((x) => <option key={x}>{x}</option>)} />
      </Toolbar>
      {failed && <p role="alert">Cannot load the families. Shorten the search or reopen the review.</p>}
      <Explorer
        {...s}
        {...{ page, fresh, failed, goal }}
        name="Families"
        headers={headers(familyColumns, q, (sort, descending) => set({ sort: sort as typeof q.sort, descending }))}
        first={(f) => safe(f.title || f.proposed || f.first || f.id)}
        choose={(f) => place('family', f.id, 'the family of versions')}
        row={(f) => [
          <bdi>{safe(f.title || f.proposed || 'No title')}</bdi>,
          <bdi>{safe(f.first || '[Not in this analysis]')}</bdi>,
          f.files,
          orderWords[f.order] ?? safe(f.order),
          f.conflicts?.length ? 'Yes' : 'None found',
        ]}
      />
    </>
  )
}

const collectionColumns: Column[] = [
  ['Title', 'name', 260],
  ['Reason', '', 230],
  ['Strength', '', 100],
  ['Files', 'files', 90],
  ['Doubts', '', 110],
  ['Decision', '', 150],
]
export const stateWords: Record<string, string> = { '': 'None yet', accepted: 'Accepted', rejected: 'Rejected', left: 'Left open on purpose' }

export function Collections(s: Shown<typeof initialCollections> & { overview?: Overview }) {
  const { api, session, slot, change, overview } = s
  const q = slot.q
  const goal = useRef<number>(undefined)
  const [asked, w] = collectionQuery(q)
  const missing = overview && !overview.collections
  const { value: page, fresh, failed } = useLoad(
    JSON.stringify([asked, w, missing]),
    () => (missing ? Promise.resolve({ total: 0, offset: 0, items: [] }) : api.collections(session, asked, w)),
    q.text ? typing : 0,
  )
  const set = (patch: Partial<typeof initialCollections>) => change({ ...slot, q: { ...q, offset: 0, ...patch } })
  const have = overview?.collections?.kinds as Record<string, number> | undefined
  const all = Object.keys(kinds).filter((k) => !have || have[k] || k === q.kind)
  const sum = (some: string[]) => (have ? ` (${count(some.reduce((n, k) => n + (have[k] ?? 0), 0))})` : '')
  return (
    <>
      <Toolbar
        {...{ slot, change, page, fresh, failed, goal }}
        title="Collections"
        about="Groups that the program proposes for one stated reason each. They are suggestions, and do not say where a file should be stored."
        what="collections"
        none={missing ? 'This review holds no collections' : q.text || q.kind !== '' || q.filter !== 'All collections' ? 'No matches' : 'No collections were found'}
      >
        <Search value={q.text} label="Search collections by title, or by path or proposed name of a member" hint="Title, path or name" change={(text) => set({ text })} />
        <Choose
          label="Reason"
          value={q.kind}
          change={(kind) => set({ kind })}
          options={
            <>
              <option value={own}>{own + sum(all.filter((k) => !elsewhere.includes(k)))}</option>
              <option value="">{'All reasons' + sum(all)}</option>
              {all.map((k) => (
                <option key={k} value={k}>
                  {kinds[k] + sum([k])}
                </option>
              ))}
            </>
          }
        />
        <Choose label="Show" value={q.filter} change={(x) => set({ filter: x as typeof q.filter })} options={Object.keys(doubts).map((x) => <option key={x}>{x}</option>)} />
      </Toolbar>
      {failed && <p role="alert">Cannot load the collections. Shorten the search or reopen the review.</p>}
      <Explorer
        {...s}
        {...{ page, fresh, failed, goal }}
        name="Collections"
        headers={headers(collectionColumns, q, (sort, descending) => set({ sort: sort as typeof q.sort, descending }))}
        first={(x) => safe(x.name || x.first || x.id)}
        choose={(x) => place('collection', x.id, 'the collection')}
        row={(x) => [
          x.name ? <bdi>{safe(x.name)}</bdi> : <>No title: {x.first ? <bdi>{safe(short(x.first))}</bdi> : safe(x.id)}</>,
          kinds[x.kind] ?? safe(x.kind),
          safe(x.strength),
          x.files,
          x.doubtful ? 'Yes' : 'None found',
          stateWords[x.state ?? ''] ?? safe(x.state ?? ''),
        ]}
      />
    </>
  )
}
