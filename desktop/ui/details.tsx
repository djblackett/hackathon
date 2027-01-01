import { useEffect, useRef, type ReactNode } from 'react'
import { Pager, useLoad } from './parts.tsx'
import { Preview } from './preview.tsx'
import { back, count, go, kinds, kins, phrase, place, range, reading, safe, short, size } from './state.ts'
import type {
  Adapter,
  CollectionDetail,
  CollectionRow,
  Evidence,
  FileRow,
  Kin,
  LinkDetail,
  LinkMember,
  LinkRow,
  MemberRow,
  Offer,
  Page,
  OpenRow,
  Patch,
  Place,
  VersionRow,
  View,
} from './state.ts'

interface Here {
  api: Adapter
  session: number
  at: Place
  open: (next: Place, focus: string) => void
  redraw: () => void
  jump: (view: View, patch?: Patch[keyof Patch]) => void
}

// The pane beside a table. It shows one place and keeps those before it.
export function Details({
  api,
  session,
  trail,
  walk,
  jump,
  leave,
}: {
  api: Adapter
  session: number
  trail: Place[]
  walk: (trail: Place[]) => void
  jump: Here['jump']
  leave: () => void // back to the table
}) {
  const at = trail.at(-1)!
  const pane = useRef<HTMLElement>(null)
  const before = trail.at(-2)
  const here: Here = {
    api,
    session,
    at,
    open(next, focus) {
      at.focus = focus
      walk(go(trail, next))
    },
    redraw: () => walk([...trail]),
    jump,
  }
  const Shown = { file: File, link: Link, copies: Copies, family: Family, collection: Collection }[at.kind]
  return (
    <aside
      id="evidence"
      ref={pane}
      tabIndex={-1}
      aria-label="Details"
      onKeyDown={(e) => {
        if (e.key === 'Escape') {
          e.preventDefault()
          if (before) walk(back(trail))
          else leave()
        }
      }}
    >
      <div className="trail">
        {before ? (
          <button onClick={() => walk(back(trail))}>
            Back to <bdi>{safe(before.name)}</bdi>
          </button>
        ) : (
          <button onClick={leave}>Back to the list</button>
        )}
      </div>
      <Shown key={trail.length + at.kind + at.id} {...here} />
    </aside>
  )
}

// After a step the heading gets the focus. After going back it holds it until
// the control that was used there has been loaded again, and then passes it on,
// unless the person has moved elsewhere.
function Title({ at, children }: { at: Place; children: ReactNode }) {
  const heading = useRef<HTMLHeadingElement>(null)
  useEffect(() => {
    const title = heading.current!
    const pane = title.closest('aside')!
    const now = document.activeElement
    if (now === document.body || pane.contains(now)) title.focus()
    const wanted = at.focus
    if (!wanted) return
    const pass = () => {
      const used = [...pane.querySelectorAll<HTMLElement>('[data-key]')].find((x) => x.dataset.key === wanted)
      if (used && document.activeElement === title) used.focus()
      if (used || document.activeElement !== title) loading.disconnect()
    }
    const loading = new MutationObserver(pass)
    loading.observe(pane, { childList: true, subtree: true })
    pass()
    return () => loading.disconnect()
  }, [at])
  return (
    <h2 tabIndex={-1} ref={heading}>
      {children}
    </h2>
  )
}

function State({ value, failed, what }: { value: unknown; failed: boolean; what: string }) {
  return (
    <div role="status">
      {failed
        ? 'This cannot be shown. It may be too large, or the reports changed. Reopen this review.'
        : value
          ? what + ' loaded'
          : 'Loading ' + what.toLowerCase() + '…'}
    </div>
  )
}

const list = (x?: string[] | null) => x?.length ? x.map(safe).join(' · ') : ''
function Fields({ of }: { of: Record<string, ReactNode> }) {
  return (
    <dl>
      {Object.entries(of).map(
        ([label, value]) =>
          value !== undefined &&
          value !== '' &&
          value !== null && (
            <div key={label}>
              <dt>{label}</dt>
              <dd>{typeof value === 'string' ? safe(value) : value}</dd>
            </div>
          ),
      )}
    </dl>
  )
}
function Points({ title, of }: { title: string; of?: string[] | null }) {
  if (!of?.length) return null
  return (
    <>
      <h3>{title}</h3>
      <ul>
        {of.map((x, i) => (
          <li key={i}>{safe(x)}</li>
        ))}
      </ul>
    </>
  )
}

const pathOf = (f: FileRow) => f.path || '[Missing path]'
function ToFile({ file, here, at }: { file: FileRow; here: Here; at: string }) {
  if (!file.path) return <span>A file that this analysis does not list</span>
  return (
    <button data-key={at} className="to" onClick={() => here.open(place('file', file.id, pathOf(file)), at)}>
      <bdi>{safe(pathOf(file))}</bdi>
    </button>
  )
}

// ---- one file

function File(here: Here) {
  const { api, session, at } = here
  const { value: d, failed } = useLoad(at.id, () => api.inspect(session, at.id))
  const f = d?.Row
  const shown = d && (Object.keys(kins) as (keyof typeof kins)[]).filter((k) => d.Kins?.[k])
  return (
    <>
      <Title at={at}>
        <bdi>{safe(at.name)}</bdi>
      </Title>
      <State value={d} failed={failed} what="Evidence" />
      {d && f && (
        <>
          <Preview api={api} session={session} file={f} kinds={(d.Previews ?? []) as ('picture' | 'text' | 'page')[]} />
          <Fields
            of={{
              'Proposed name': f.proposed,
              Basis: f.borrowed ? 'Borrowed from a related file, see below' : f.basis,
              Confidence: f.confidence,
              Level: f.level,
              Review: f.review,
              'Detected format': f.format || 'Unknown',
              Category: f.type,
              Size: size(f.bytes),
              Finding: f.finding,
              Damage: f.damage,
              'Incomplete reading': f.notRead,
              Reason: d.Why,
              Check: d.Check,
              'No proposal of its own': d.Abstain,
              Support: list(d.Support),
              Conflicts: list(d.Conflicts),
              Unverified: list(d.Unverified),
              'Other names found': list(d.Alternatives?.map((a) => `${a.name} (${a.level}, from ${a.basis})`)),
            }}
          />
          <Offers d={d} here={here} />
          <h3>Related files</h3>
          {!shown!.length && <p>The reports relate this file to no other.</p>}
          {shown!.map((k) =>
            k === 'equal' ? (
              <section key={k}>
                <h4>
                  {kins.equal.title} · {d.Kins!.equal}
                </h4>
                <p>{kins.equal.about}</p>
                <button
                  data-key="copies"
                  onClick={() => here.open(place('copies', f.id, 'the group of equal files'), 'copies')}
                >
                  Show all {d.Kins!.equal! + 1} equal files
                </button>
              </section>
            ) : (
              <Links key={k} kin={k as Kin} here={here} />
            ),
          )}
          <Memberships d={d} here={here} />
        </>
      )}
    </>
  )
}

const uses: Record<string, string> = {
  proposed: 'Offered first. It still needs a person’s decision.',
  alternative: 'Offered beside other names, because the relation is uncertain.',
  rejected: 'Considered and not offered.',
}

// A borrowed name is never shown without its source and the relation that
// carried it.
function Offers({ d, here }: { d: Evidence; here: Here }) {
  if (!d.Offers?.length) return null
  return (
    <>
      <h3>Names from related files · {d.OffersInAll}</h3>
      {d.OffersInAll > d.Offers.length && <p>The first {d.Offers.length} are shown.</p>}
      {d.Offers.map((o: Offer, i) => (
        <section key={i} className="offer">
          <h4>
            <bdi>{safe(o.Name)}</bdi>
          </h4>
          <p>{uses[o.Use] ?? safe(o.Use)}</p>
          <dl>
            <div>
              <dt>The name describes</dt>
              <dd>
                <ToFile file={o.Source} here={here} at={'source ' + i} />
              </dd>
            </div>
            <div>
              <dt>Carried over because this file</dt>
              <dd>
                <button
                  data-key={'why ' + i}
                  className="to"
                  onClick={() => here.open(place('link', o.Link, 'a relation', d.Row.id), 'why ' + i)}
                >
                  {o.Relation === 'same-content'
                    ? 'has the same bytes'
                    : 'may be connected with it: ' + (o.Reading ? reading(o.Reading) : safe(o.Relation))}
                </button>{' '}
                ({safe(o.Strength)}
                {o.Verified ? ', checked completely' : ', not verified'})
              </dd>
            </div>
          </dl>
          <Fields
            of={{
              Why: o.Why,
              'What crossed': list(o.Claims?.map((c) => `${c.is}: ${c.text}`)),
              'Left out': list(o.LeftOut),
              Conflicts: list(o.Conflicts),
              'What this does not say': list(o.Limits),
            }}
          />
        </section>
      ))}
    </>
  )
}

// Where the file was grouped. A file can be in several collections, and that
// decides nothing about its place.
function Memberships({ d, here }: { d: Evidence; here: Here }) {
  const some: CollectionRow[] = d.Collections ?? []
  const open: OpenRow[] = d.Unsettled ?? []
  if (!some.length && !open.length) return null
  return (
    <>
      <h3>Proposed collections · {d.CollectionsInAll}</h3>
      {d.CollectionsInAll > 1 && <p>It is in several. That does not say which one matters, or where the file should be stored.</p>}
      {d.CollectionsInAll > some.length && <p>The first {some.length} are shown.</p>}
      <ul className="links">
        {some.map((x) => (
          <li key={x.id}>
            <button
              data-key={'collection ' + x.id}
              className="to"
              onClick={() => here.open(place('collection', x.id, 'the collection', d.Row.id), 'collection ' + x.id)}
            >
              <bdi>{safe(x.name || 'No title: ' + (x.first ? short(x.first) : x.id))}</bdi>
            </button>
            <div className="sure">
              {kinds[x.kind] ?? safe(x.kind)} · {safe(x.strength)} · {count(x.files)} files · {decided(x)}
            </div>
          </li>
        ))}
      </ul>
      {open.map((x, i) => (
        <section key={i}>
          <h4>Fits {x.fits} files and joined none</h4>
          <p>
            {safe(x.why)} ({reading(x.how)})
          </p>
          <ul className="links">
            {x.candidates?.map((f, k) => (
              <li key={k}>
                <ToFile file={f} here={here} at={`fits ${i} ${k}`} />
              </li>
            ))}
          </ul>
        </section>
      ))}
    </>
  )
}

const fewLinks = 10
function Links({ kin, here }: { kin: Kin; here: Here }) {
  const { api, session, at } = here
  const offset = at.offsets[kin] ?? 0
  const { value, fresh, failed } = useLoad(`${at.id} ${kin} ${offset}`, () =>
    api.related(session, at.id, kin, { offset, limit: fewLinks }),
  )
  const about = kins[kin as keyof typeof kins]
  return (
    <section aria-busy={!fresh}>
      <h4>
        {about.title}
        {value && ' · ' + value.total}
      </h4>
      <p>{about.about}</p>
      {failed && <p role="alert">These relations cannot be shown.</p>}
      <ul className="links">
        {value?.items?.map((x) => (
          <LinkLine key={x.id} x={x} here={here} />
        ))}
      </ul>
      <Turn of={value} here={here} list={kin} size={fewLinks} what={about.title} fresh={fresh} />
    </section>
  )
}

// A family of versions has a view of its own, which says more than the relation.
const linkPlace = (x: { id: string; type: string }, from: string) =>
  x.type === 'versions' ? place('family', x.id, 'the family of versions', from) : place('link', x.id, 'a relation', from)

function LinkLine({ x, here }: { x: LinkRow; here: Here }) {
  const key = 'link ' + x.id
  return (
    <li>
      <span>This file {phrase(x.type, x.role)} </span>
      {x.other ? (
        <ToFile file={x.other} here={here} at={'file ' + x.id} />
      ) : x.files === 1 ? (
        <span>a file that this analysis does not list</span>
      ) : (
        <span>
          {x.files} files{x.type === 'refers-to' && ', and nothing decides which'}
        </span>
      )}
      <div className="sure">
        <Sure strength={x.strength} what={x.reading} its={x.readingStrength} />
        {!!x.conflicts && ' · has conflicts'}
        {x.through && ' · found by comparing an equal copy of this file'}
      </div>
      <button data-key={key} onClick={() => here.open(linkPlace(x, here.at.id), key)}>
        {x.type === 'versions' ? 'Family of versions' : 'Evidence'}
      </button>
    </li>
  )
}

// What was found and what it suggests are two statements, and each keeps its
// own word of the report.
function Sure({ strength, what, its }: { strength: string; what?: string; its?: string }) {
  return (
    <>
      Found: <b>{safe(strength)}</b>
      {what && (
        <>
          {' '}
          · Suggests {reading(what)}: <b>{safe(its || 'unknown')}</b>
        </>
      )}
    </>
  )
}

// ---- one relation

const percent = (x: number) => Math.round(x * 100) + ' %'
function measures(d: LinkDetail): Record<string, ReactNode> {
  const t = d.text
  const p = d.picture
  return {
    'Text in common': t
      ? `${percent(t.from)} of one and ${percent(t.to)} of the other (${t.words[0]} and ${t.words[1]} words)${t.estimated ? ', estimated from a sample' : ''}`
      : '',
    'Numbers, dates and names at the same places': t ? `${t.equalValues} equal, ${t.differentValues} different` : '',
    'Pictures compared': p
      ? `${p.from.join(' × ')} and ${p.to.join(' × ')} pixels, reduced to ${p.comparedAt}; ${percent(p.differs)} differs`
      : '',
    'Allowed for': list(p?.changes),
    'Share of the picture that could be read': p?.seen ? percent(p.seen) : '',
    'Equal bytes': d.sharedBytes ? size(d.sharedBytes) : '',
  }
}

const roles = (type: string, role: string) =>
  role === 'from' || role === 'to'
    ? phrase(type, role) + (role === 'from' ? ' the second' : ' the first')
    : role === 'candidate'
      ? 'fits, and was not chosen'
      : ''

const someFiles = 25
function Link(here: Here) {
  const { api, session, at } = here
  const offset = at.offsets.members ?? 0
  const { value: d, fresh, failed } = useLoad(at.id + ' ' + offset, () =>
    api.link(session, at.id, { offset, limit: someFiles }),
  )
  const kin = d && kins[d.kin as keyof typeof kins]
  return (
    <>
      <Title at={at}>
        {kin ? kin.title : 'Relation'}
      </Title>
      <State value={d} failed={failed} what="Evidence" />
      {d && (
        <>
          <p>{kin?.about}</p>
          <p className="sure">
            <Sure strength={d.strength} what={d.reading?.what} its={d.reading?.strength} />
          </p>
          <Members page={d.members} here={here} says={(m: LinkMember) => [m.says && 'states ' + safe(m.says), roles(d.type, m.role)]} fresh={fresh} />
          <h3>Evidence</h3>
          <ul>
            {d.evidence?.map((e, i) => (
              <li key={i}>
                {safe(e.what)}
                <div className="sure">
                  {e.origin === 'stated' ? 'Stated by a file, not checked' : 'Compared by the program'}
                  {e.at && ' · at: ' + safe(e.at)}
                  {e.name && ' · stored name: ' + safe(e.name)}
                  {!!e.more && ` · ${e.more} more`}
                  {e.check && ' · ' + safe(e.check)}
                </div>
              </li>
            ))}
            {!d.evidence?.length && <li>The report lists none besides what it suggests.</li>}
          </ul>
          <Fields of={measures(d)} />
          <Points title="Why it suggests this" of={d.reading?.because} />
          {d.order && (
            <>
              <h3>Order of the versions</h3>
              <p>
                {d.order === 'complete'
                  ? 'The documents state a complete order.'
                  : d.order === 'partial'
                    ? 'The documents state an order for some of them.'
                    : 'Nothing in the documents settles an order.'}
              </p>
              <ol>
                {d.steps?.map((s, i) => (
                  <li key={i}>
                    <ToFile file={s.earlier} here={here} at={'earlier ' + i} /> comes before{' '}
                    <ToFile file={s.later} here={here} at={'later ' + i} />
                    <div className="sure">{list(s.because)}</div>
                  </li>
                ))}
              </ol>
              {d.stepsInAll! > (d.steps?.length ?? 0) && <p>{d.stepsInAll} steps in all.</p>}
            </>
          )}
          <Points title="Conflicts" of={d.conflicts} />
          <Points title="What this does not show" of={d.limits} />
        </>
      )}
    </>
  )
}

function Members({
  page,
  here,
  says,
  fresh,
}: {
  page: { total: number; offset: number; items: LinkMember[] | null }
  here: Here
  says: (m: LinkMember) => (string | undefined | false)[]
  fresh: boolean
}) {
  const from = here.at.from
  return (
    <>
      <h3>Files · {page.total}</h3>
      <ul className="links" aria-busy={!fresh}>
        {page.items?.map((m, i) => (
          <li key={i}>
            {m.unlisted ? (
              <span>A file that this analysis does not list</span>
            ) : (
              <ToFile file={m.file} here={here} at={'file ' + m.file.id} />
            )}
            <div className="sure">
              {[m.file.id === from && 'the file you came from', size(m.file.bytes), m.file.proposed && 'proposed: ' + safe(m.file.proposed) + (m.file.borrowed ? ' (borrowed)' : ''), ...says(m)]
                .filter(Boolean)
                .join(' · ')}
            </div>
          </li>
        ))}
      </ul>
      <Turn of={page} here={here} list="members" size={someFiles} what="files" fresh={fresh} />
    </>
  )
}

// ---- equal files

function Copies(here: Here) {
  const { api, session, at } = here
  const offset = at.offsets.members ?? 0
  const { value: d, fresh, failed } = useLoad(at.id + ' ' + offset, () =>
    api.copies(session, at.id, { offset, limit: someFiles }),
  )
  const g = d?.group
  return (
    <>
      <Title at={at}>
        {kins.equal.title}
      </Title>
      <State value={d} failed={failed} what="Group" />
      {d && g && (
        <>
          <p>
            {g.files} files have the same bytes. That does not say which one is the original, or that any of them is
            needless.
          </p>
          <Fields
            of={{
              'One file': size(g.bytes),
              'All files together': size(g.total),
              'All but one': size(g.extra) + '. This is arithmetic, not space that is safe to free.',
              'Stored more than once':
                g.reclaimable === undefined || g.reclaimable === null
                  ? 'Unknown. The scan did not record how these files are stored.'
                  : size(g.reclaimable) +
                    (g.linked ? `. ${g.linked} of the paths share storage with another one.` : '.') +
                    ' A file system may still free less.',
              'Names from their own evidence': `${g.named} of ${g.files} files`,
              'Shown first': g.lookWhy,
              Notes: list(g.notes),
            }}
          />
          <Members
            page={{ ...d.members, items: d.members.items?.map((file) => ({ file, role: 'member' })) ?? null }}
            here={here}
            says={(m) => [m.file.confidence && 'confidence: ' + safe(m.file.confidence), m.file.damage && 'damage reported']}
            fresh={fresh}
          />
        </>
      )}
    </>
  )
}

// ---- a family of versions

const listed = (here: Here, key: string, label: string, query: NonNullable<Patch['files']>['only']) => (
  <button data-key={key} onClick={() => here.jump('files', { only: query })}>
    {label}
  </button>
)

// The relations that connect a member with the one that it was compared with.
function With({ of, here, at }: { of?: LinkRow[] | null; here: Here; at: string }) {
  return (
    <>
      {of?.map((x, i) => {
        const key = `${at} ${i}`
        return (
          <div key={x.id} className="sure">
            It {phrase(x.type, x.role)} that one. <Sure strength={x.strength} what={x.reading} its={x.readingStrength} />{' '}
            <button data-key={key} onClick={() => here.open(linkPlace(x, here.at.id), key)}>
              Evidence
            </button>
          </div>
        )
      })}
    </>
  )
}

// The way through a long list of the pane, and which part of it is shown.
function Turn({
  of,
  here,
  list,
  size,
  what,
  fresh,
}: {
  of?: Page<unknown>
  here: Here
  list: string
  size: number
  what: string
  fresh: boolean
}) {
  if (!of || of.total <= size) return null
  return (
    <div className="turn">
      <span role="status">{fresh ? range(of) : 'Loading…'}</span>
      <Pager
        offset={of.offset}
        shown={of.items?.length ?? 0}
        total={of.total}
        size={size}
        what={what}
        fresh={fresh}
        move={(to) => {
          here.at.offsets[list] = to
          here.redraw()
        }}
      />
    </div>
  )
}

function Family(here: Here) {
  const { api, session, at } = here
  const offset = at.offsets.members ?? 0
  const { value: d, fresh, failed } = useLoad(at.id + ' ' + offset, () => api.family(session, at.id, { offset, limit: someFiles }))
  const f = d?.family
  return (
    <>
      <Title at={at}>{f?.title || f?.proposed ? <bdi>{safe(f.title || f.proposed!)}</bdi> : 'Family of versions'}</Title>
      <State value={d} failed={failed} what="Family" />
      {d && f && (
        <>
          <p>
            {count(f.files)} documents that may be versions of one another (<b>{safe(f.reading.strength)}</b>). Each was compared
            with one of them, not with all others.
          </p>
          <div className="does">
            {listed(here, 'list', 'List them under Files', { label: 'members of this family', query: { family: f.id } })}
            {d.collection && (
              <button data-key="group" onClick={() => here.open(place('collection', d.collection!, 'the collection'), 'group')}>
                The collection that rests on it
              </button>
            )}
          </div>
          <h3>Order</h3>
          <p>
            {f.order === 'complete'
              ? d.places
                ? 'The documents state a complete order. They are listed from the earliest to the latest.'
                : 'The report calls the order complete, but its statements contradict each other. So none is shown.'
              : f.order === 'partial'
                ? 'The documents state an order for some of them only, so the list below is in no order.'
                : 'Nothing in the documents settles an order. The list below is in no order, and the first one is not the oldest.'}
          </p>
          <Fields
            of={{
              'Pairs with a stated order': f.order === 'none' && !d.ordered ? '' : `${count(d.ordered)} of ${count(d.pairs)}`,
              'Without any statement': d.silent && f.order === 'partial' ? count(d.silent) + ' documents' : '',
              'Not used for the order': 'dates of the files, their names and their length',
            }}
          />
          <Points title="Contradictions" of={f.conflicts} />
          <h3>Documents · {count(d.members.total)}</h3>
          <p>
            Compared with: <ToFile file={d.first} here={here} at="first" />
          </p>
          {f.order === 'complete' && !!d.places ? (
            <ol className="links" start={offset + 1} aria-busy={!fresh}>
              {versions(d.members.items, here, d.first.id, d.places)}
            </ol>
          ) : (
            <ul className="links" aria-busy={!fresh}>
              {versions(d.members.items, here, d.first.id)}
            </ul>
          )}
          <Turn of={d.members} here={here} list="members" size={someFiles} what="documents" fresh={fresh} />
          {d.steps > 0 && <Steps here={here} />}
          <Points title="Why it suggests versions" of={f.reading.because} />
          <Points title="What this does not show" of={d.limits} />
        </>
      )}
    </>
  )
}

const versions = (some: VersionRow[] | null, here: Here, first: string, places?: number) =>
  some?.map((m, i) => (
    <li key={i}>
      {m.unlisted ? <span>A file that this analysis does not list</span> : <ToFile file={m.file} here={here} at={'file ' + m.file.id} />}
      <div className="sure">
        {[
          places && `Place ${m.place} of ${places} as stated`,
          m.says ? 'states ' + safe(m.says) : 'states no version or date that was recorded',
          m.file.proposed && 'proposed: ' + safe(m.file.proposed) + (m.file.borrowed ? ' (borrowed)' : ''),
          m.file.id === here.at.from && 'the file you came from',
          m.file.id === first && 'the others were compared with this one',
          m.file.damage && 'damage reported',
        ]
          .filter(Boolean)
          .join(' · ')}
      </div>
      <With of={m.with} here={here} at={'with ' + m.file.id} />
    </li>
  ))

const fewSteps = 10
function Steps({ here }: { here: Here }) {
  const { api, session, at } = here
  const offset = at.offsets.steps ?? 0
  const { value, fresh, failed } = useLoad(`${at.id} steps ${offset}`, () => api.steps(session, at.id, { offset, limit: fewSteps }))
  return (
    <section aria-busy={!fresh}>
      <h3>What the order rests on{value && ' · ' + count(value.total)}</h3>
      <p>These are statements in the documents. They can be wrong or forged. What follows from others is left out.</p>
      {failed && <p role="alert">These statements cannot be shown.</p>}
      <ul className="links">
        {value?.items?.map((s, i) => (
          <li key={i}>
            <ToFile file={s.earlier} here={here} at={`earlier ${i}`} /> comes before <ToFile file={s.later} here={here} at={`later ${i}`} />
            <div className="sure">{list(s.because) || 'The report gives no reason.'}</div>
          </li>
        ))}
      </ul>
      <Turn of={value} here={here} list="steps" size={fewSteps} what="statements" fresh={fresh} />
    </section>
  )
}

// ---- a collection

const decided = (x: CollectionRow) =>
  x.into
    ? 'put into another collection by a person'
    : x.state === 'accepted'
      ? 'accepted by a person'
      : x.state === 'rejected'
        ? 'rejected by a person'
        : x.state === 'left'
          ? 'left open by a person'
          : x.reviewed
            ? 'seen by a person, not decided'
            : 'nobody has decided'

const standing = (d: CollectionDetail) => {
  if (d.kind === 'manual') return 'A person put these files together.'
  if (d.state === 'accepted') return 'The program proposed this group, and a person accepted that the files belong together.'
  if (d.state === 'rejected') return 'The program proposed this group, and a person rejected it.'
  return 'The program proposes this group. Nobody has confirmed it.'
}

function Collection(here: Here) {
  const { api, session, at } = here
  const offset = at.offsets.members ?? 0
  const { value: d, fresh, failed } = useLoad(at.id + ' ' + offset, () => api.collection(session, at.id, { offset, limit: someFiles }))
  return (
    <>
      <Title at={at}>{d?.name ? <bdi>{safe(d.name)}</bdi> : 'Collection without a title'}</Title>
      <State value={d} failed={failed} what="Collection" />
      {d && (
        <>
          <p className={d.state === 'accepted' || d.kind === 'manual' ? 'standing person' : 'standing'}>
            {standing(d)} It does not say where the files should be stored.
          </p>
          <div className="does">
            {listed(here, 'list', 'List them under Files', { label: d.name ? `members of “${safe(d.name)}”` : 'members of this collection', query: { collection: d.id } })}
            {d.link && (
              <button
                data-key="link"
                onClick={() =>
                  here.open(
                    d.kind === 'versions'
                      ? place('family', d.link!, 'the family of versions')
                      : d.kind === 'equal-files'
                        ? place('copies', d.link!.replace(/^content-/, ''), 'the group of equal files')
                        : place('link', d.link!, 'the relation'),
                    'link',
                  )
                }
              >
                {d.kind === 'versions' ? 'Order of these versions' : d.kind === 'equal-files' ? 'Sizes and storage' : 'The relation behind it'}
              </button>
            )}
          </div>
          <Fields
            of={{
              'Why they are together': d.why,
              'What that does not prove': d.limit,
              Strength: d.strength + ', that of the weakest member',
              Title: d.name ? d.nameWhy : 'None. ' + (d.nameWhy ?? ''),
              'Other titles found': list(d.otherNames?.map((t) => t.name + (t.why ? ` (${t.why})` : ''))),
              Decision: decided(d) + (d.edited ? ', and changed by a person' : ''),
              'Taken out by a person': d.removed ? count(d.removed) + ' files' : '',
              Id: d.id,
            }}
          />
          <Points title="Evidence" of={d.evidence} />
          <Points title="Contradictions" of={d.conflicts} />
          <Points title="What to look at" of={d.look} />
          {(!!d.undecided || !!d.overlap) && (
            <>
              <h3>Unclear membership</h3>
              <p>
                {[
                  d.undecided && `${count(d.undecided)} of these also fit another collection of this kind, and nothing decides between them.`,
                  d.overlap && `${count(d.overlap)} of these are in other collections as well, for other reasons. That is no contradiction.`,
                ]
                  .filter(Boolean)
                  .join(' ')}
              </p>
            </>
          )}
          <h3>Members · {count(d.page.total)}</h3>
          <p>
            {d.files > d.members && `One file stands for all with the same bytes, ${count(d.files)} in all. `}
            {d.center && (
              <>
                Compared with: <ToFile file={d.center} here={here} at="center" />
              </>
            )}
          </p>
          <ul className="links" aria-busy={!fresh}>
            {d.page.items?.map((m, i) => (
              <Member key={i} m={m} d={d} here={here} />
            ))}
          </ul>
          <Turn of={d.page} here={here} list="members" size={someFiles} what="members" fresh={fresh} />
        </>
      )}
    </>
  )
}

const fewNotes = 5
function Member({ m, d, here }: { m: MemberRow; d: CollectionDetail; here: Here }) {
  const f = m.file as FileRow
  return (
    <li>
      <ToFile file={f} here={here} at={'file ' + f.id} />
      <div className="sure">
        {[
          f.id === d.center?.id ? 'the others were compared with this one' : m.how && m.how !== 'center' && 'joined as ' + reading(m.how),
          m.strength && safe(m.strength),
          m.states && 'states ' + safe(m.states),
          f.proposed && 'proposed: ' + safe(f.proposed) + (f.borrowed ? ' (borrowed)' : ''),
          m.copies && count(m.copies) + ' more with the same bytes',
          f.id === d.openFirst?.id && 'suggested to open first',
          f.id === here.at.from && 'the file you came from',
        ]
          .filter(Boolean)
          .join(' · ')}
      </div>
      {m.undecided && <div className="doubt">It fits another collection of this kind as well.</div>}
      {!!m.also && <div className="sure">Also in {count(m.also)} other collections. Open the file to see them.</div>}
      {[...(m.against ?? []).slice(0, fewNotes).map((x) => ['Against: ', x]), ...[...(m.evidence ?? []), ...(m.notes ?? [])].slice(0, fewNotes).map((x) => ['', x])].map(([what, x], i) => (
        <div key={i} className={what ? 'doubt' : 'sure'}>
          {what}
          {safe(x)}
        </div>
      ))}
      <With of={m.with} here={here} at={'with ' + f.id} />
    </li>
  )
}
