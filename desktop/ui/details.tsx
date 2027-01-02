import { useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { calledText, decision } from './lists.tsx'
import { Chip, Confidence, FileName, Fold, Pager, Roots, Strength, useLoad } from './parts.tsx'
import { Preview, Thumbnails } from './preview.tsx'
import { back, bases, cares, count, files, findings, format, go, kinds, kins, phrase, place, range, reading, safe, short, size, where } from './state.ts'
import { useTaste } from './taste.tsx'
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
  leave: (shut?: boolean) => void // back to the table, and shut ends the details
}) {
  const at = trail.at(-1)!
  const pane = useRef<HTMLElement>(null)
  const before = trail.at(-2)
  const { look } = useTaste()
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
      style={{ width: look.inspector + '%' }}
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
          <button onClick={() => walk(back(trail))} title={safe(before.name)}>
            Back to <bdi>{safe(before.kind === 'file' ? short(before.name) : before.name)}</bdi>
          </button>
        ) : (
          <button onClick={() => leave()}>Back to list</button>
        )}
        <button onClick={() => leave(true)}>Close details</button>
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

// Heard, and seen only while it has something to say: what is shown says itself.
function State({ value, failed, name }: { value: unknown; failed: boolean; name: string }) {
  return (
    <div role="status" className={value && !failed ? 'hide' : undefined}>
      {failed ? 'This cannot be shown. It may be too large, or the reports changed. Reopen this review.' : value ? 'Details of ' + safe(name) + ' shown' : 'Loading…'}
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
function Points({ title, of }: { title?: string; of?: string[] | null }) {
  if (!of?.length) return null
  return (
    <>
      {title && <h3>{title}</h3>}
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
    <button data-key={at} className="to" title={safe(pathOf(file))} onClick={() => here.open(place('file', file.id, pathOf(file)), at)}>
      <FileName path={file.path} />
    </button>
  )
}

// ---- one file

// Puts the full path where it can be pasted. Nothing else is told about it.
function CopyPath({ path }: { path: string }) {
  const [done, tell] = useState('')
  return (
    <>
      <button
        data-key="copy path"
        className="to"
        onClick={() =>
          navigator.clipboard.writeText(path).then(
            () => tell('Copied'),
            () => tell('Could not be copied. The full path is under “File details”.'),
          )
        }
      >
        Copy path
      </button>
      <span role="status" className="muted">
        {done}
      </span>
    </>
  )
}

const fewReasons = 2
function File(here: Here) {
  const { api, session, at } = here
  const { value: d, failed } = useLoad(at.id, () => api.inspect(session, at.id))
  const f = d?.Row
  const shown = d && (Object.keys(kins) as (keyof typeof kins)[]).filter((k) => d.Kins?.[k])
  const folds = (at.folds ??= {})
  const name = where(at.name).name || at.name
  const reasons = d?.Support ?? []
  const marks = f ? [f.damage && 'Damaged', f.notRead && 'Read incompletely', ['unreadable', 'not-examined'].includes(f.finding) && findings[f.finding]].filter((x): x is string => !!x) : []
  const more = d && (reasons.length > fewReasons || d.Conflicts?.length || d.Unverified?.length || d.Alternatives?.length || d.Why || d.Check)
  return (
    <>
      <Title at={at}>
        <FileName path={at.name} plain />
      </Title>
      <div className="chips muted">
        <span>
          {f && `${format(f.format)}, ${size(f.bytes)}`}
          <Folder path={at.name} />
        </span>
        {f && <CopyPath path={pathOf(f)} />}
      </div>
      <State value={d} failed={failed} name={name} />
      {d && f && (
        <>
          <section className="lead" aria-label="Proposed name">
            {f.proposed ? (
              <>
                <div className="muted">Proposed name</div>
                <div className="proposal">
                  <bdi>{safe(f.proposed)}</bdi>
                </div>
                <div className="chips">
                  <Confidence of={f.confidence} long />
                  {cares[f.review] && <Chip tone={f.review === 'check' ? 'warn' : undefined}>{cares[f.review]}</Chip>}
                  {f.borrowed && <Chip>Borrowed from a related file</Chip>}
                </div>
              </>
            ) : (
              <div className="proposal">No proposed name</div>
            )}
            {reasons.length > 0 ? (
              <ul className="plain">
                {reasons.slice(0, fewReasons).map((x, i) => (
                  <li key={i}>{safe(x)}</li>
                ))}
              </ul>
            ) : (
              !f.proposed && <p>{sentence(d.Abstain || d.Why)}</p>
            )}
          </section>
          {marks.length > 0 && (
            <div className="chips">
              {marks.map((x) => (
                <Chip key={x} tone="warn">
                  {x}
                </Chip>
              ))}
            </div>
          )}
          {(f.damage || f.notRead) && (
            <p className="doubt">
              {[f.damage, f.notRead].filter(Boolean).map((x) => sentence(x!)).join(' ')}
            </p>
          )}
          <Preview api={api} session={session} file={f} kinds={(d.Previews ?? []) as ('picture' | 'text' | 'page')[]} />
          <Offers d={d} here={here} />
          <h3>Related files</h3>
          {!shown!.length && <p className="muted">None in the reports.</p>}
          {shown!.map((k) =>
            k === 'equal' ? (
              <section key={k}>
                <h4>
                  {kins.equal.title} · {count(d.Kins!.equal!)}
                </h4>
                <button data-key="copies" className="to" onClick={() => here.open(place('copies', f.id, 'duplicates'), 'copies')}>
                  Show all {count(d.Kins!.equal! + 1)} equal files
                </button>
              </section>
            ) : (
              <Links key={k} kin={k as Kin} here={here} />
            ),
          )}
          <Memberships d={d} here={here} />
          {more && (
            <Fold title="Naming evidence" name="naming" folds={folds}>
              <Points of={reasons} />
              <Fields
                of={{
                  'Based on': f.borrowed ? 'A related file, see above' : (bases[f.basis ?? ''] ?? f.basis),
                  'Kind of name': f.level,
                  Finding: findings[f.finding] ?? f.finding,
                  Reason: d.Why,
                  'To check': d.Check,
                  'No own name because': d.Abstain,
                  Against: list(d.Conflicts),
                  'Not verified': list(d.Unverified),
                  'Other names found': list(d.Alternatives?.map((a) => `${a.name} (${a.level}, ${(bases[a.basis] ?? a.basis).toLowerCase()})`)),
                }}
              />
            </Fold>
          )}
          <Fold title="File details" name="details" folds={folds}>
            <Fields of={{ 'Full path': pathOf(f), Size: `${size(f.bytes)} (${count(f.bytes)} bytes)`, Format: f.format || 'Unknown', Category: f.type, Damage: f.damage, 'Incomplete reading': f.notRead }} />
          </Fold>
        </>
      )}
    </>
  )
}

const sentence = (s = '') => {
  const t = safe(s)
  return t && t[0].toUpperCase() + t.slice(1) + (/[.!?]$/.test(t) ? '' : '.')
}
function Folder({ path }: { path: string }) {
  const roots = useContext(Roots)
  const { folder } = where(path, roots)
  return folder ? (
    <>
      {' '}
      in <bdi>{safe(folder)}</bdi>
    </>
  ) : null
}

const uses: Record<string, string> = {
  proposed: 'Offered first, for a person to decide.',
  alternative: 'An alternative only, because the relation is uncertain.',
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
              <dt>Name taken from</dt>
              <dd>
                <ToFile file={o.Source} here={here} at={'source ' + i} />
              </dd>
            </div>
            <div>
              <dt>Offered because this file</dt>
              <dd>
                <button
                  data-key={'why ' + i}
                  className="to"
                  onClick={() => here.open(place('link', o.Link, 'relationship', d.Row.id), 'why ' + i)}
                >
                  {o.Relation === 'same-content'
                    ? 'has the same bytes'
                    : 'may be connected with it: ' + (o.Reading ? reading(o.Reading) : safe(o.Relation))}
                </button>{' '}
                (relationship {safe(o.Strength)}
                {o.Verified ? ', checked completely' : ', not verified'})
              </dd>
            </div>
          </dl>
          <Fields of={{ Conflicts: list(o.Conflicts) }} />
          <Fold title="Why this name, and its limits" name={'offer ' + i} folds={(here.at.folds ??= {})}>
            <Fields
              of={{
                Why: o.Why,
                'Taken over': list(o.Claims?.map((c) => `${c.is}: ${c.text}`)),
                'Left out': list(o.LeftOut),
                Limitations: list(o.Limits),
              }}
            />
          </Fold>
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
      <h3>Suggested collections · {d.CollectionsInAll}</h3>
      {d.CollectionsInAll > some.length && <p>The first {some.length} are shown.</p>}
      <ul className="links">
        {some.map((x) => (
          <li key={x.id}>
            <button
              data-key={'collection ' + x.id}
              className="to"
              onClick={() => here.open(place('collection', x.id, 'collection', d.Row.id), 'collection ' + x.id)}
            >
              <bdi>{calledText(x.name, x.label, x.first)}</bdi>
            </button>
            <div className="sure">
              {kinds[x.kind] ?? safe(x.kind)} · <Strength of={x.strength} /> · {files(x.files)} · {decided(x)}
            </div>
          </li>
        ))}
      </ul>
      {open.map((x, i) => (
        <section key={i}>
          <h4>Fits {files(x.fits)}, grouped with none</h4>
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
        {value && ' · ' + count(value.total)}
      </h4>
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
  x.type === 'versions' ? place('family', x.id, 'versions', from) : place('link', x.id, 'relationship', from)

function LinkLine({ x, here }: { x: LinkRow; here: Here }) {
  const key = 'link ' + x.id
  return (
    <li>
      <span>{sentenceless(phrase(x.type, x.role))} </span>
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
      <button data-key={key} className="to" onClick={() => here.open(linkPlace(x, here.at.id), key)}>
        {x.type === 'versions' ? 'All versions' : 'Evidence'}
      </button>
    </li>
  )
}

const sentenceless = (s: string) => s && s[0].toUpperCase() + s.slice(1)

// What was found and what it suggests are two statements, and each keeps its
// own word of the report.
function Sure({ strength, what, its }: { strength: string; what?: string; its?: string }) {
  return (
    <>
      Found: <Strength of={strength} />
      {what && (
        <>
          {' '}
          · Suggests {reading(what)}: <Strength of={its || 'unknown'} />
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
  const folds = (at.folds ??= {})
  return (
    <>
      <Title at={at}>{kin ? kin.title : 'Relationship'}</Title>
      <State value={d} failed={failed} name="the relationship" />
      {d && (
        <>
          <p>
            <Sure strength={d.strength} what={d.reading?.what} its={d.reading?.strength} />
          </p>
          <p className="muted">{kin?.about}</p>
          <Members page={d.members} here={here} says={(m: LinkMember) => [m.says && 'states ' + safe(m.says), roles(d.type, m.role)]} fresh={fresh} />
          <Points title="Conflicts" of={d.conflicts} />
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
            {!d.evidence?.length && <li>None listed besides what it suggests.</li>}
          </ul>
          <Fields of={measures(d)} />
          <Points title="Why it suggests this" of={d.reading?.because} />
          {d.order && (
            <>
              <h3>Order of the versions</h3>
              <p>
                {d.order === 'complete' ? 'Stated completely.' : d.order === 'partial' ? 'Stated for some of them.' : 'Not stated.'}
              </p>
              <ol>
                {d.steps?.map((s, i) => (
                  <li key={i}>
                    <ToFile file={s.earlier} here={here} at={'earlier ' + i} /> comes before <ToFile file={s.later} here={here} at={'later ' + i} />
                    <div className="sure">{list(s.because)}</div>
                  </li>
                ))}
              </ol>
              {d.stepsInAll! > (d.steps?.length ?? 0) && <p>{d.stepsInAll} steps in all.</p>}
            </>
          )}
          {!!d.limits?.length && (
            <Fold title="Limitations" name="limits" folds={folds}>
              <Points of={d.limits} />
            </Fold>
          )}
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
  plain,
}: {
  plain?: boolean // the size is the same for all, and is told above
  page: { total: number; offset: number; items: LinkMember[] | null }
  here: Here
  says: (m: LinkMember) => (string | undefined | false)[]
  fresh: boolean
}) {
  const from = here.at.from
  return (
    <>
      <h3>Files · {count(page.total)}</h3>
      <ul className="links" aria-busy={!fresh}>
        {page.items?.map((m, i) => (
          <li key={i}>
            {m.unlisted ? (
              <span>A file that this analysis does not list</span>
            ) : (
              <ToFile file={m.file} here={here} at={'file ' + m.file.id} />
            )}
            <div className="sure">
              {[m.file.id === from && 'the file you came from', !plain && size(m.file.bytes), m.file.proposed && 'proposed: ' + safe(m.file.proposed) + (m.file.borrowed ? ' (borrowed)' : ''), ...says(m)]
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
  const folds = (at.folds ??= {})
  return (
    <>
      <Title at={at}>{kins.equal.title}</Title>
      <State value={d} failed={failed} name="the group of equal files" />
      {d && g && (
        <>
          <p>
            {files(g.files)} with identical content, {size(g.bytes)} each
          </p>
          <div className="chips">
            <Strength of="proven" />
            {g.named < g.files && <span className="muted">{`${count(g.named)} of ${count(g.files)} named from their own evidence`}</span>}
          </div>
          <Members
            plain
            page={{ ...d.members, items: d.members.items?.map((file) => ({ file, role: 'member' })) ?? null }}
            here={here}
            says={(m) => [m.file.confidence && safe(m.file.confidence) + ' confidence', m.file.damage && 'damaged']}
            fresh={fresh}
          />
          <h3>Storage</h3>
          <Fields
            of={{
              'All together': size(g.total),
              'All but one': size(g.extra) + ', by arithmetic only',
              'Stored more than once':
                g.reclaimable === undefined || g.reclaimable === null
                  ? 'Unknown. The scan did not record how these files are stored.'
                  : size(g.reclaimable) + (g.linked ? `. ${count(g.linked)} of the paths share storage with another one.` : ''),
            }}
          />
          <p className="muted">None of these numbers says what is safe to free.</p>
          <Fold title="How they were compared" name="how" folds={folds}>
            <p>Every byte was compared by checksum (SHA-256). That does not say which file is the original, or that any of them is needless. A file system may free less than it stores.</p>
            <Fields of={{ 'Listed first': g.lookWhy, Notes: list(g.notes) }} />
          </Fold>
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
            <button data-key={key} className="to" onClick={() => here.open(linkPlace(x, here.at.id), key)}>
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
  const folds = (at.folds ??= {})
  // Only an order that is complete and without contradiction has places.
  const places = f?.order === 'complete' ? d?.places : 0
  return (
    <>
      <Title at={at}>{f?.title ? <bdi>{safe(f.title)}</bdi> : 'Versions of one document'}</Title>
      <State value={d} failed={failed} name="the versions" />
      {d && f && (
        <>
          {!f.title && (f.label || f.proposed) && (
            <p className="muted">
              Untitled, {f.label ? 'named like' : 'includes'} <bdi>{safe(f.label || f.proposed!)}</bdi>
            </p>
          )}
          <div className="chips">
            <span>{files(f.files)}</span>
            <Strength of={f.reading.strength} />
            {!!f.conflicts?.length && <Chip tone="warn">Contradictions</Chip>}
          </div>
          <div className="does">
            {listed(here, 'list', 'View in Files', { label: 'members of this family', query: { family: f.id } })}
            {d.collection && (
              <button data-key="group" onClick={() => here.open(place('collection', d.collection!, 'collection'), 'group')}>
                View collection
              </button>
            )}
          </div>
          <h3>
            {places ? 'In stated order' : 'In no order'} · {count(d.members.total)}
          </h3>
          {!places && (
            <p className="doubt">
              {f.order === 'complete'
                ? 'The statements about the order contradict each other, so none is shown.'
                : f.order === 'partial'
                  ? 'The documents state an order for only some of them.'
                  : 'The documents state no order.'}
            </p>
          )}
          {places ? (
            <ol className="links" start={offset + 1} aria-busy={!fresh}>
              {versions(d.members.items, here, places)}
            </ol>
          ) : (
            <ul className="links" aria-busy={!fresh}>
              {versions(d.members.items, here)}
            </ul>
          )}
          <Turn of={d.members} here={here} list="members" size={someFiles} what="versions" fresh={fresh} />
          <Points title="Contradictions" of={f.conflicts} />
          <Fold title="Evidence" name="evidence" folds={folds}>
            <Points title="Why these may be versions" of={f.reading.because} />
            <p>
              Each was compared with one of them, not with all others: <ToFile file={d.first} here={here} at="first" />
            </p>
            {d.members.items?.map((m, i) => !!m.with?.length && (
              <section key={i}>
                <h4>
                  <FileName path={m.file.path} plain />
                </h4>
                <With of={m.with} here={here} at={'with ' + m.file.id} />
              </section>
            ))}
          </Fold>
          <Fold title="Basis of the order" name="order" folds={folds}>
            <Fields
              of={{
                'Pairs with a stated order': f.order === 'none' && !d.ordered ? '' : `${count(d.ordered)} of ${count(d.pairs)}`,
                'Without any statement': d.silent && f.order === 'partial' ? files(d.silent) : '',
                'Not used': 'File dates, file names and length',
              }}
            />
            {d.steps > 0 && <Steps here={here} />}
          </Fold>
          {!!d.limits?.length && (
            <Fold title="Limitations" name="limits" folds={folds}>
              <Points of={d.limits} />
            </Fold>
          )}
        </>
      )}
    </>
  )
}

const position = (place: number, places: number) => (place === 1 ? 'Earliest stated' : place === places ? 'Latest stated' : '')
const versions = (some: VersionRow[] | null, here: Here, places?: number) =>
  some?.map((m, i) => (
    <li key={i}>
      {m.unlisted ? <span>A file that this analysis does not list</span> : <ToFile file={m.file} here={here} at={'file ' + m.file.id} />}{' '}
      {!!places && !!position(m.place!, places) && <Chip>{position(m.place!, places)}</Chip>}
      <div className="sure">
        {[
          m.says ? 'States ' + safe(m.says) : 'States no version or date',
          m.file.proposed && 'proposed: ' + safe(m.file.proposed) + (m.file.borrowed ? ' (borrowed)' : ''),
          m.file.id === here.at.from && 'the file you came from',
          m.file.damage && 'damaged',
        ]
          .filter(Boolean)
          .join(' · ')}
      </div>
    </li>
  ))

const fewSteps = 10
function Steps({ here }: { here: Here }) {
  const { api, session, at } = here
  const offset = at.offsets.steps ?? 0
  const { value, fresh, failed } = useLoad(`${at.id} steps ${offset}`, () => api.steps(session, at.id, { offset, limit: fewSteps }))
  return (
    <section aria-busy={!fresh}>
      <h3>Statements{value && ' · ' + count(value.total)}</h3>
      <p>Found in the documents. They can be wrong or forged. What follows from others is left out.</p>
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
  x.into ? 'merged into another by a person' : x.state ? decision(x) + ' by a person' : x.reviewed ? 'Seen by a person, undecided' : 'Unreviewed'

const standing = (d: CollectionDetail) => {
  if (d.kind === 'manual') return 'Grouped by a person'
  if (d.state === 'accepted') return 'Suggested, accepted by a person'
  if (d.state === 'rejected') return 'Suggested, rejected by a person'
  return 'Suggested, ' + decided(d).replace(/^./, (x) => x.toLowerCase())
}

function Collection(here: Here) {
  const { api, session, at } = here
  const offset = at.offsets.members ?? 0
  const { value: d, fresh, failed } = useLoad(at.id + ' ' + offset, () => api.collection(session, at.id, { offset, limit: someFiles }))
  const folds = (at.folds ??= {})
  const like = d && (d.label || (d.first && short(d.first)))
  const pictures = d?.page.items?.map((m) => m.file as FileRow).filter((f) => f.format?.startsWith('image/')) ?? []
  const doubts = !!d && (!!d.undecided || !!d.overlap || !!d.conflicts?.length || !!d.look?.length)
  return (
    <>
      <Title at={at}>{d?.name ? <bdi>{safe(d.name)}</bdi> : 'Untitled collection'}</Title>
      <State value={d} failed={failed} name="the collection" />
      {d && (
        <>
          {!d.name && like && (
            <p className="muted">
              {d.label ? 'Named like' : 'Includes'} <bdi>{safe(like)}</bdi>
            </p>
          )}
          <div className="chips">
            <span>
              {files(d.files)}, {(kinds[d.kind] ?? safe(d.kind)).toLowerCase()}
            </span>
            <Strength of={d.strength} />
            <Chip tone={d.state === 'accepted' || d.kind === 'manual' ? 'person' : undefined}>{standing(d)}</Chip>
            {d.doubtful && <Chip tone="warn">Doubts</Chip>}
          </div>
          <div className="does">
            {listed(here, 'list', 'View in Files', { label: d.name ? `members of “${safe(d.name)}”` : 'members of this collection', query: { collection: d.id } })}
            {d.link && (
              <button
                data-key="link"
                onClick={() =>
                  here.open(
                    d.kind === 'versions'
                      ? place('family', d.link!, 'versions')
                      : d.kind === 'equal-files'
                        ? place('copies', d.link!.replace(/^content-/, ''), 'duplicates')
                        : place('link', d.link!, 'relationship'),
                    'link',
                  )
                }
              >
                {d.kind === 'versions' ? 'View versions' : d.kind === 'equal-files' ? 'View duplicates' : 'View relationship'}
              </button>
            )}
          </div>
          <h3>Members · {count(d.page.total)}</h3>
          {d.files > d.members && <p className="muted">Files with identical content are listed once.</p>}
          {pictures.length > 1 && <Thumbnails key={offset} api={api} session={session} files={pictures} open={(f) => here.open(place('file', f.id, pathOf(f)), 'file ' + f.id)} />}
          <ul className="links" aria-busy={!fresh}>
            {d.page.items?.map((m, i) => (
              <Member key={i} m={m} d={d} here={here} />
            ))}
          </ul>
          <Turn of={d.page} here={here} list="members" size={someFiles} what="members" fresh={fresh} />
          {doubts && (
            <>
              <h3>Doubts</h3>
              <Points of={[...(d.conflicts ?? []), ...(d.look ?? [])]} />
              {!!d.undecided && <p>{count(d.undecided)} of these also fit another collection of this kind, and nothing decides between them.</p>}
              {!!d.overlap && <p className="muted">{count(d.overlap)} of these are in other collections as well, for other reasons. That is no contradiction.</p>}
            </>
          )}
          <Fold title="Relationship" name="why" folds={folds}>
            <p>{sentence(d.why)}</p>
            <Points of={d.evidence} />
            {d.center && (
              <p>
                Compared with: <ToFile file={d.center} here={here} at="center" />
              </p>
            )}
          </Fold>
          <Fold title="Limitations" name="limits" folds={folds}>
            {d.limit && <p>{sentence(d.limit)}</p>}
            <p>A collection is a suggestion. It does not say where the files should be stored.</p>
          </Fold>
          <Fold title="Technical details" name="technical" folds={folds}>
            <Fields
              of={{
                Title: d.name ? d.nameWhy : 'None: ' + (d.nameWhy || 'no reason given'),
                'Other titles found': list(d.otherNames?.map((t) => t.name + (t.why ? ` (${t.why})` : ''))),
                Strength: d.strength + ', that of the weakest member',
                Decision: decided(d) + (d.edited ? ', and changed by a person' : ''),
                'Taken out by a person': d.removed ? files(d.removed) : '',
                Id: d.id,
              }}
            />
          </Fold>
        </>
      )}
    </>
  )
}

const fewNotes = 5
function Member({ m, d, here }: { m: MemberRow; d: CollectionDetail; here: Here }) {
  const f = m.file as FileRow
  const against = (m.against ?? []).slice(0, fewNotes)
  const notes = [...(m.evidence ?? []), ...(m.notes ?? [])].slice(0, fewNotes)
  return (
    <li>
      <ToFile file={f} here={here} at={'file ' + f.id} />
      <div className="sure">
        {[
          format(f.format),
          f.proposed && 'proposed: ' + safe(f.proposed) + (f.borrowed ? ' (borrowed)' : ''),
          m.how && m.how !== 'center' && reading(m.how) + (m.strength ? ` (${safe(m.strength)})` : ''),
          m.states && 'states ' + safe(m.states),
          m.copies && files(m.copies, 'identical copy', 'identical copies'),
          f.id === d.openFirst?.id && d.page.total > 1 && 'suggested to open first',
          f.id === here.at.from && 'the file you came from',
        ]
          .filter(Boolean)
          .join(' · ')}
      </div>
      {m.undecided && <div className="doubt">Also fits another collection of this kind</div>}
      {against.map((x, i) => (
        <div key={i} className="doubt">
          Against: {safe(x)}
        </div>
      ))}
      {(notes.length > 0 || !!m.also || !!m.with?.length) && (
        <Fold title="Evidence" name={'member ' + f.id} folds={(here.at.folds ??= {})}>
          {notes.map((x, i) => (
            <div key={i}>{safe(x)}</div>
          ))}
          {!!m.also && <div>Also in {files(m.also, 'other collection')}</div>}
          <With of={m.with} here={here} at={'with ' + f.id} />
        </Fold>
      )}
    </li>
  )
}
