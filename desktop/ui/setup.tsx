import { useEffect, useId, useRef, useState, type ReactNode } from 'react'
import { abilities, chosen, ready, words } from './job.ts'
import { Fold, useLoad } from './parts.tsx'
import { count, files, safe, size } from './state.ts'
import type { Ability, Counted, Desk, Preflight, Selection, Settings } from './state.ts'

const volumes: Record<string, string> = { local: '', removable: 'On a removable drive', network: 'On another computer', unknown: 'The kind of drive is not known' }

// Which folders, what to look for, and where results go.
export function Setup({
  desk,
  selection: s,
  choose,
  settings,
  set,
  back,
  next,
}: {
  desk: Desk
  selection: Selection
  choose: (ask: () => Promise<Selection | null>) => Promise<void>
  settings: Settings
  set: (s: Settings) => void
  back: () => void
  next: () => void
}) {
  const { value: able, failed } = useLoad(JSON.stringify(settings), () => desk.abilities(settings), 150)
  const change = (x: Partial<Settings>) => set({ ...settings, ...x })
  const find = (id: string) => able?.find((a) => a.id === id)
  const on: Record<(typeof chosen)[number], keyof Settings> = { pictures: 'Pictures', ocr: 'OCR', labels: 'Labels', describe: 'Describe', recover: 'Recover' }
  const roots = s.Roots ?? []
  const usable = roots.length > 0 && roots.every((r) => !r.problem) && !s.Place.Problem
  const deeper = settings.OCR || settings.Describe
  return (
    <main className="screen">
      <h2 tabIndex={-1} className="title">
        New analysis
      </h2>
      <div className="columns">
        <div>
          <section aria-labelledby="folders">
            <h3 id="folders">Folders</h3>
            <ul className="past">
              {roots.map((r, i) => (
                <li key={r.path}>
                  <bdi>{safe(r.path)}</bdi>
                  {volumes[r.volume] && <p className="sure">{volumes[r.volume]}</p>}
                  {r.problem && <p className="doubt">Can’t be analysed: {safe(r.problem)}</p>}
                  <button onClick={() => choose(() => desk.remove(i, r.path))} aria-label={`Remove ${safe(r.path)}`}>
                    Remove
                  </button>
                </li>
              ))}
            </ul>
            {!roots.length && <p>No folder is chosen.</p>}
            <button onClick={() => choose(() => desk.chooseSource(roots.length > 0))}>{roots.length ? 'Add another folder…' : 'Choose a folder…'}</button>
            <p className="muted">With everything inside them. Links are not followed.</p>
          </section>
          <section aria-labelledby="where">
            <h3 id="where">Results</h3>
            <p>
              <bdi>{safe(s.Place.Path)}</bdi>
              {s.Place.Usual ? ' (default)' : ''}
            </p>
            {s.Place.Problem && <p className="doubt">{safe(s.Place.Problem)}</p>}
            <div className="does">
              <button onClick={() => choose(desk.choosePlace)}>Change…</button>
              {!s.Place.Usual && <button onClick={() => choose(desk.usualPlace)}>Use the default</button>}
            </div>
            <p className="muted">Each analysis gets a new folder there. Results hold names, paths and text of your files and stay until you delete them.</p>
          </section>
        </div>
        <section aria-labelledby="look">
          <h3 id="look">Look for</h3>
          {failed && <p role="alert">These settings don’t fit together. Check the advanced settings.</p>}
          <p>
            Always: {['names', 'text', 'copies', 'related', 'versions', 'collections'].map((id) => abilities[id].title.toLowerCase()).join(', ')}.
          </p>
          <ul className="options">
            {chosen.map((id) => (
              <Option key={id} a={find(id)} id={id} on={!!settings[on[id]]} set={(x) => change({ [on[id]]: x })} />
            ))}
          </ul>
          {settings.OCR && find('pages')?.standing === 'missing' && (
            <p className="doubt">Scanned PDFs stay unread: {safe(find('pages')!.detail ?? 'a program is missing')}.</p>
          )}
          <fieldset>
            <legend>Thoroughness</legend>
            {(
              [
                ['fast', 'Fast', 'Checks files for names and stored text.'],
                ['balanced', 'Balanced', 'Reads unclear text again, and describes a few pictures that have no name.'],
                ['deep', 'Deep', 'Tries more on each file. Takes much longer, and can’t name what holds no evidence.'],
              ] as const
            ).map(([v, title, what]) => (
              <label key={v}>
                <input type="radio" name="depth" checked={settings.Depth === v} onChange={() => change({ Depth: v as Settings['Depth'] })} /> <b>{title}.</b> {what}
              </label>
            ))}
            {!deeper && <p className="sure">No effect now: it concerns text recognition and picture descriptions, which are off.</p>}
            {settings.Describe && settings.Depth === 'fast' && <p className="doubt">“Fast” never describes pictures. Choose “Balanced” or “Deep” for that.</p>}
          </fieldset>
          <Fold title="Advanced settings">
            <div className="fields">
              <Num label="Files read at the same time" value={settings.Workers} set={(Workers) => change({ Workers })} about="More is faster until memory or the drive is busy. 1 to 32." />
              <Num label="Memory for comparing files, in MB" value={settings.MemoryMB} set={(MemoryMB) => change({ MemoryMB })} about="With too little, some comparisons are left out, and the results say so." />
              <Num label="Memory to leave free, in MB" value={settings.KeepFreeMB} set={(KeepFreeMB) => change({ KeepFreeMB })} about="Work that needs much memory isn’t started below this." />
              <Num label="Time limit for each step that has one, in minutes" value={settings.Minutes} set={(Minutes) => change({ Minutes })} about="0 means none. What was not reached is listed in the results." />
              <label>
                Languages for text recognition{' '}
                <input value={settings.Languages} placeholder="eng" maxLength={60} spellCheck={false} onChange={(e) => change({ Languages: e.target.value.trim() })} />
                <small>As Tesseract calls them, such as eng+fra. They must be installed.</small>
              </label>
              <label>
                Describe pictures with{' '}
                <select value={settings.GPU ? 'gpu' : 'cpu'} onChange={(e) => change({ GPU: e.target.value === 'gpu' })}>
                  <option value="cpu">the processor</option>
                  <option value="gpu">the graphics card</option>
                </select>
                <small>Nothing else can use the graphics card. If it can’t be used, pictures stay without a description.</small>
              </label>
              <Check label="Plain letters only in proposed names" on={settings.PlainNames} set={(PlainNames) => change({ PlainNames })} />
              {(['transactions', 'identifying'] as const).map((id) => {
                const k = id === 'transactions' ? 'Transactions' : 'Identifying'
                return <Check key={id} label={abilities[id].title} on={settings[k]} set={(x) => change({ [k]: x })} about={abilities[id].about} />
              })}
            </div>
          </Fold>
          <Fold title="What leaves this computer">
            <p>The analysis downloads, installs and sends nothing. Files that exist only in a cloud are left alone, because Windows would fetch them.</p>
          </Fold>
        </section>
      </div>
      <div className="foot">
        <button className="primary" disabled={!usable || failed} onClick={next}>
          Check before starting
        </button>
        <button onClick={back}>Cancel</button>
        {!usable && <span className="doubt">{roots.length ? 'Solve the problems above first.' : 'Choose a folder first.'}</span>}
      </div>
    </main>
  )
}

function Option({ id, a, on, set }: { id: string; a?: Ability; on: boolean; set: (on: boolean) => void }) {
  const hint = useId()
  const missing = a && (a.standing === 'missing' || a.standing === 'model')
  return (
    <li>
      <label>
        <input type="checkbox" checked={on} disabled={!a || (missing && !on)} aria-describedby={hint} onChange={(e) => set(e.target.checked)} /> <b>{abilities[id].title}</b>
      </label>
      <div id={hint}>
        <p>{abilities[id].about}</p>
        {a && (
          <p className={missing ? 'doubt' : 'sure'}>
            {ready(a)}
            {a.detail ? `: ${safe(a.detail)}` : ''}
          </p>
        )}
      </div>
    </li>
  )
}

function Check({ label, on, set, about }: { label: string; on: boolean; set: (on: boolean) => void; about?: string }) {
  return (
    <label>
      <input type="checkbox" checked={on} onChange={(e) => set(e.target.checked)} /> {label}
      {about && <small>{about}</small>}
    </label>
  )
}

function Num({ label, value, set, about }: { label: string; value: number; set: (n: number) => void; about: string }) {
  const [text, write] = useState(String(value))
  return (
    <label>
      {label}{' '}
      <input
        inputMode="numeric"
        size={8}
        maxLength={7}
        value={text}
        onChange={(e) => {
          const t = e.target.value.replace(/\D/g, '')
          write(t)
          if (t) set(Number(t))
        }}
        onBlur={() => write(String(value))}
      />
      <small>{about}</small>
    </label>
  )
}

const room = (mb: number) => (mb < 0 ? 'unknown' : size(mb * 1024 * 1024))

// Everything that can be known before the start. Counting reads names and
// sizes, and is no part of the analysis.
export function Before({
  desk,
  settings,
  back,
  begin,
  busy,
}: {
  desk: Desk
  settings: Settings
  back: () => void
  begin: (trusted: boolean) => void
  busy: boolean
}) {
  const [counted, tell] = useState<Counted>()
  const [trusted, trust] = useState(false)
  const [error, fail] = useState('')
  const done = counted && !counted.Running
  const { value: c, failed } = useLoad(`check ${done ? counted.ID : 0}`, () => desk.check(settings))
  const id = counted?.Running ? counted.ID : 0
  async function start() {
    fail('')
    try {
      tell(await desk.count())
    } catch (e) {
      fail(words(e))
    }
  }
  // Counting over a network takes long, so a person starts it there.
  const far = c?.Roots?.some((r) => r.volume === 'network')
  const begun = useRef(false)
  useEffect(() => {
    if (!c || far || begun.current || c.Problems?.length) return
    begun.current = true
    start()
  }, [c, far])
  useEffect(() => {
    if (!id) return
    let on = true
    const timer = setInterval(
      () =>
        desk.counting(id).then(
          (x) => on && tell(x),
          () => on && tell(undefined),
        ),
      250,
    )
    return () => {
      on = false
      clearInterval(timer)
      desk.stopCounting(id)
    }
  }, [id, desk])
  const f = counted?.Found
  const does = c?.Abilities?.filter((a) => a.on && a.standing !== 'missing' && a.standing !== 'model') ?? []
  const lacks = c?.Abilities?.filter((a) => a.on && !does.includes(a)) ?? []
  return (
    <main className="screen">
      <h2 tabIndex={-1} className="title">
        Check before starting
      </h2>
      {failed && <p role="alert">The check failed. Go back and look at the folders and settings.</p>}
      {!c && !failed && <p role="status">Checking…</p>}
      {c && (
        <>
          {!!c.Problems?.length && (
            <div role="alert">
              <p>The analysis can’t start yet:</p>
              <ul>
                {c.Problems.map((x) => (
                  <li key={x}>{safe(x)}</li>
                ))}
              </ul>
            </div>
          )}
          <div className="columns">
            <div>
              <section aria-labelledby="size">
                <h3 id="size">Files</h3>
                <ul className="past">
                  {c.Roots?.map((r) => (
                    <li key={r.path}>
                      <bdi>{safe(r.path)}</bdi>
                    </li>
                  ))}
                </ul>
                {error && <p role="alert">{error}</p>}
                {counted?.Running && (
                  <p>
                    <span role="status">Counting the files. This is not the analysis yet.</span> {count(counted.Seen)} names so far.{' '}
                    <button onClick={() => desk.stopCounting(counted.ID)}>Stop counting</button>
                  </p>
                )}
                {!counted && far && (
                  <p>
                    <button onClick={start}>Count the files</button> This can take long over a network.
                  </p>
                )}
                {done && f && (
                  <div role="status">
                    {counted.Problem && <p>{safe(counted.Problem)}</p>}
                    <p>
                      {counted.Whole ? '' : 'At least '}
                      {files(f.files)}, {size(f.bytes)} in {files(f.folders, 'folder')}.{f.files > 0 && ` The largest has ${size(f.largest)}.`}
                    </p>
                    {f.links + f.special > 0 && <p>{files(f.links + f.special, 'link or special file', 'links and special files')} will be left alone.</p>}
                    {f.cloud > 0 && <p>{files(f.cloud)} are only in a cloud ({size(f.cloudBytes)}) and will be left alone, as opening them would fetch them.</p>}
                    {f.closed > 0 && <p>{files(f.closed, 'folder or file', 'folders or files')} can’t be accessed. They will be listed as not read.</p>}
                  </div>
                )}
                <p>
                  <b>Your files stay as they are.</b> They are opened for reading only.
                </p>
              </section>
              <section aria-labelledby="room">
                <h3 id="room">Space</h3>
                <dl className="numbers">
                  <dt>A new folder in</dt>
                  <dd>
                    <bdi>{safe(c.Place.Path)}</bdi>
                  </dd>
                  <dt>Free space there</dt>
                  <dd>
                    {room(c.FreeDiskMB)}
                    {c.NeededMB >= 0 && `. Results will need very roughly ${room(c.NeededMB)}, more if the files hold much text.`}
                  </dd>
                  <dt>Free memory</dt>
                  <dd>
                    {room(c.FreeMemoryMB)}. Reading {files(settings.Workers)} at the same time may use about {room(c.WorkersMB)}, and single large files more.
                  </dd>
                </dl>
              </section>
            </div>
            <div>
              <section aria-labelledby="who">
                <h3 id="who">How files are opened</h3>
                <p>
                  <b>The processes that read the files are not contained.</b> They have your permissions, so analyse only files that you trust.
                </p>
                {c.Contained && (
                  <div className="warn">
                    <p>Contained mode is on, but it covers previews only, not an analysis.</p>
                    <label>
                      <input type="checkbox" checked={trusted} onChange={(e) => trust(e.target.checked)} /> I trust these files. Analyse them without containment.
                    </label>
                  </div>
                )}
                <Fold title="Which processes open files">
                  <ul>
                    {c.Readers?.map((r) => (
                      <li key={r.name}>
                        {safe(r.name)}: {r.contained ? 'contained' : 'not contained'}
                      </li>
                    ))}
                  </ul>
                </Fold>
              </section>
              <section aria-labelledby="work">
                <h3 id="work">Work</h3>
                <ul>
                  {does.map((a) => (
                    <li key={a.id}>
                      {abilities[a.id]?.title ?? safe(a.id)}
                      {a.device ? ` (on the ${a.device === 'gpu' ? 'graphics card' : 'processor'})` : ''}
                    </li>
                  ))}
                </ul>
                {lacks.length > 0 && (
                  <>
                    <p>Not possible on this computer, so left out:</p>
                    <ul>
                      {lacks.map((a) => (
                        <li key={a.id}>
                          {abilities[a.id]?.title ?? safe(a.id)}: {safe(a.detail ?? 'not installed')}
                        </li>
                      ))}
                    </ul>
                  </>
                )}
                <p className="muted">How long it takes depends on what is in the files.</p>
              </section>
              {!!c.Notes?.length && (
                <section aria-labelledby="notes">
                  <h3 id="notes">Please note</h3>
                  <ul>
                    {c.Notes.map((x) => (
                      <li key={x}>{safe(x)}</li>
                    ))}
                  </ul>
                </section>
              )}
            </div>
          </div>
        </>
      )}
      <div className="foot">
        <button className="primary" disabled={busy || !c || !!c.Problems?.length || (c.Contained && !trusted)} onClick={() => begin(trusted)}>
          Start analysis
        </button>
        <button disabled={busy} onClick={back}>
          Change folders or settings
        </button>
        {c?.Contained && !trusted && <span className="doubt">Confirm first that you trust the files.</span>}
        {counted?.Running && <span className="muted">You don’t have to wait for the count.</span>}
      </div>
    </main>
  )
}
