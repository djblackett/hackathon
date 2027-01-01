import { useEffect, useRef, type ReactNode } from 'react'
import { Pager, useLoad } from './parts.tsx'
import { back, go, kins, phrase, place, reading, safe, size } from './state.ts'
import type { Adapter, Evidence, FileRow, Kin, LinkDetail, LinkMember, LinkRow, Offer, Place } from './state.ts'

interface Here {
  api: Adapter
  session: number
  at: Place
  open: (next: Place, focus: string) => void
  redraw: () => void
}

// The pane beside a table. It shows one place and keeps those before it.
export function Details({
  api,
  session,
  trail,
  walk,
  leave,
}: {
  api: Adapter
  session: number
  trail: Place[]
  walk: (trail: Place[]) => void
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
  }
  const View = { file: File, link: Link, copies: Copies }[at.kind]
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
      <View key={trail.length + at.kind + at.id} {...here} />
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
      {value && value.total > fewLinks && (
        <Pager
          offset={value.offset}
          shown={value.items?.length ?? 0}
          total={value.total}
          size={fewLinks}
          what={about.title}
          fresh={fresh}
          move={(to) => {
            at.offsets[kin] = to
            here.redraw()
          }}
        />
      )}
    </section>
  )
}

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
      <button data-key={key} onClick={() => here.open(place('link', x.id, 'a relation', here.at.id), key)}>
        Evidence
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
      {page.total > someFiles && (
        <Pager
          offset={page.offset}
          shown={page.items?.length ?? 0}
          total={page.total}
          size={someFiles}
          what="files"
          fresh={fresh}
          move={(to) => {
            here.at.offsets.members = to
            here.redraw()
          }}
        />
      )}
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
