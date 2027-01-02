import { useContext, useRef, type ReactNode } from 'react'
import { Chip, Confidence, FileName, Roots, Strength, useLoad } from './parts.tsx'
import {
  cares,
  collectionQuery,
  copyQuery,
  count,
  doubts,
  elsewhere,
  familyQuery,
  filters,
  format,
  initial,
  initialCollections,
  initialCopies,
  initialVersions,
  inside,
  kinds,
  orders,
  own,
  place,
  query,
  safe,
  short,
  size,
  where,
} from './state.ts'
import type { Filter, Overview } from './state.ts'
import { Choose, Explorer, Headers, Search, sorted, Toolbar, type Column, type Shown } from './table.tsx'
import { useTaste } from './taste.tsx'

const fileColumns: Column[] = [
  ['File', 'path', 300],
  ['Proposed name', 'name', 240],
  ['Confidence', 'confidence', 105],
  ['Review', 'review', 110],
  ['Type', 'type', 120],
  ['Size', 'size', 80],
  ['Notes', '', 190],
]

// Typing waits a moment for further letters. Everything else is asked at once.
const typing = 100

export function Files(s: Shown<typeof initial> & { overview?: Overview }) {
  const { api, session, slot, change, overview } = s
  const q = slot.q
  const roots = useContext(Roots)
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
        headers={<Headers view="files" columns={fileColumns} q={q} set={set} />}
        order={sorted(fileColumns, q)}
        first={(f) => safe(f.path)}
        label={(f) => safe(inside(f.path, roots) || '[Missing path]')}
        choose={(f) => place('file', f.id, f.path || '[Missing path]')}
        row={(f) => [
          <FileName path={f.path} />,
          f.proposed ? (
            <bdi title={safe(f.proposed)}>
              {safe(f.proposed)}
              {f.borrowed && <span className="muted"> (borrowed)</span>}
            </bdi>
          ) : (
            <span className="muted">None</span>
          ),
          <Confidence of={f.confidence} />,
          cares[f.review] ?? safe(f.review),
          <span title={safe(f.format ?? '')}>{format(f.format)}</span>,
          size(f.bytes),
          <Notes of={[!!f.damage && 'Damaged', f.finding === 'unreadable' && 'Not readable', f.finding === 'not-examined' && 'Not reached', !!f.notRead && 'Incomplete']} copies={f.copies} />,
        ]}
      />
    </>
  )
}

const Notes = ({ of, copies }: { of: (string | false)[]; copies?: number }) => (
  <>
    {of.filter(Boolean).map((x) => (
      <Chip key={x as string} tone="warn">
        {x}
      </Chip>
    ))}{' '}
    {!!copies && <Chip>Duplicates</Chip>}
  </>
)

const copyColumns: Column[] = [
  ['One of the files', 'path', 340],
  ['Files', 'files', 75],
  ['Size of each', 'size', 105],
  ['All together', 'total', 110],
  ['All but one', 'extra', 110],
  ['Named', 'named', 85],
]

export function Duplicates(s: Shown<typeof initialCopies>) {
  const { api, session, slot, change } = s
  const q = slot.q
  const roots = useContext(Roots)
  const goal = useRef<number>(undefined)
  const asked = copyQuery(q)
  const { value: page, fresh, failed } = useLoad(JSON.stringify(asked), () => api.duplicates(session, asked), q.text ? typing : 0)
  const set = (patch: Partial<typeof initialCopies>) => change({ ...slot, q: { ...q, offset: 0, ...patch } })
  return (
    <>
      <Toolbar
        {...{ slot, change, page, fresh, failed, goal }}
        title="Exact duplicates"
        about="Each group holds files with exactly the same bytes. That does not say which one is the original, or that any of them can go."
        what="groups"
        none={q.text ? 'No matches' : 'No equal files'}
      >
        <Search value={q.text} label="Search groups by path or proposed name of a file" hint="Path or proposed name" change={(text) => set({ text })} />
      </Toolbar>
      {failed && <p role="alert">Cannot load the groups. Shorten the search or reopen the review.</p>}
      <Explorer
        {...s}
        {...{ page, fresh, failed, goal }}
        name="Groups"
        headers={<Headers view="duplicates" columns={copyColumns} q={q} set={set} />}
        order={sorted(copyColumns, q)}
        first={(g) => safe(g.path)}
        label={(g) => safe(inside(g.path, roots))}
        choose={(g) => place('copies', g.id, 'duplicates')}
        row={(g) => [<FileName path={g.path} />, g.files, size(g.bytes), size(g.total), size(g.extra), `${g.named} of ${g.files}`]}
      />
    </>
  )
}

// What a group without a title is called by: what the names of its members have
// in common, or one of them, and where it is. It is marked, as it is no title.
export function Called({ title, like, path }: { title?: string; like?: string; path?: string }) {
  const { folder, name } = where(path ?? '', useContext(Roots))
  if (title) return <bdi>{safe(title)}</bdi>
  return (
    <>
      <span className="muted">Untitled{(like || name) && ': '}</span>
      <bdi>{safe(like || name)}</bdi>
      {folder && <span className="muted"> in {safe(folder.replace(/[\\/]$/, ''))}</span>}
    </>
  )
}
export const calledText = (title?: string, like?: string, path?: string) => safe(title || (like || path ? 'Untitled: ' + (like || short(path!)) : 'Untitled'))

const familyColumns: Column[] = [
  ['Document', 'name', 300],
  ['Strength', 'strength', 105],
  ['Files', 'files', 75],
  ['Order', 'order', 115],
  ['Conflicts', 'conflicts', 105],
  ['Compared with', 'path', 260],
]
export const orderWords: Record<string, string> = { complete: 'Complete', partial: 'Partial', none: 'Not stated' }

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
        about="Files that may be versions of one document. Their order comes only from what the documents state, never from file dates or names."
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
        headers={<Headers view="versions" columns={familyColumns} q={q} set={set} />}
        order={sorted(familyColumns, q)}
        first={(f) => calledText(f.title, f.label || f.proposed, f.first)}
        choose={(f) => place('family', f.id, 'versions')}
        row={(f) => [
          <Called title={f.title} like={f.label || f.proposed} path={f.first} />,
          <Strength of={f.reading.strength} />,
          f.files,
          orderWords[f.order] ?? safe(f.order),
          f.conflicts?.length ? <Chip tone="warn">Conflicts</Chip> : 'None found',
          f.first ? <FileName path={f.first} /> : '[Not in this analysis]',
        ]}
      />
    </>
  )
}

const collectionColumns: Column[] = [
  ['Title', 'name', 300],
  ['Reason', 'kind', 180],
  ['Strength', 'strength', 105],
  ['Files', 'files', 75],
  ['Doubts', 'doubts', 105],
  ['Decision', 'decision', 120],
]
export const decision = (x: { state?: string; reviewed?: boolean }): ReactNode =>
  ({ accepted: 'Accepted', rejected: 'Rejected', left: 'Left open' })[x.state ?? ''] ?? (x.state ? safe(x.state) : x.reviewed ? 'Seen, undecided' : 'Unreviewed')

export function Collections(s: Shown<typeof initialCollections> & { overview?: Overview }) {
  const { api, session, slot, change, overview } = s
  const q = slot.q
  const taste = useTaste()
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
        about="Groups that the program suggests, each for one stated reason. They don’t say where a file should be stored."
        what="collections"
        none={missing ? 'This review holds no collections' : q.text || q.kind !== '' || q.filter !== 'All collections' ? 'No matches' : 'No collections were found'}
      >
        <Search value={q.text} label="Search collections by title, or by path or proposed name of a member" hint="Title, path or name" change={(text) => set({ text })} />
        <Choose
          label="Reason"
          value={q.kind}
          change={(kind) => {
            set({ kind })
            if (kind === own || !kind) taste.view('collections', { everything: !kind })
          }}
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
        headers={<Headers view="collections" columns={collectionColumns} q={q} set={set} />}
        order={sorted(collectionColumns, q)}
        first={(x) => calledText(x.name, x.label, x.first)}
        choose={(x) => place('collection', x.id, 'collection')}
        row={(x) => [
          <Called title={x.name} like={x.label} path={x.first} />,
          kinds[x.kind] ?? safe(x.kind),
          <Strength of={x.strength} />,
          x.files,
          x.doubtful ? <Chip tone="warn">Doubts</Chip> : 'None found',
          decision(x),
        ]}
      />
    </>
  )
}
