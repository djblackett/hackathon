import { createContext, useContext, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Latest, count, restricted, safe, short } from './state.ts'
import type { Adapter, Containment, FileRow, Image, Text } from './state.ts'

// Whether each file that is opened shows its preview at once. Kept for this
// review only, and off at first: a preview opens the file.
export const AsIGo = createContext<[boolean, (on: boolean) => void]>([false, () => {}])

// Asked once, as the answer starts a process.
let limits: Promise<Containment> | undefined

// Numbers of all previews, for the bridge: only the newest counts.
let asked = 0

type Kind = 'picture' | 'text' | 'page'
const names: Record<Kind, string> = { picture: 'picture', text: 'text', page: 'page' }
type Shown = { kind: 'text'; text: Text } | { kind: 'picture' | 'page'; image: Image }

// A small view of what is in a file. The file is opened only when this is asked
// for, in a process of its own, and what comes back is a new picture or text.
export function Preview({ api, session, file, kinds }: { api: Adapter; session: number; file: FileRow; kinds: Kind[] }) {
  const [always, setAlways] = useContext(AsIGo)
  const [wanted, want] = useState<{ kind: Kind; page: number } | undefined>(
    always && kinds[0] ? { kind: kinds[0], page: 1 } : undefined,
  )
  const [shown, show] = useState<{ of?: typeof wanted; what?: Shown }>({})
  const lane = useRef(new Latest()).current
  const title = useId()
  const [about, tell] = useState<ReturnType<typeof restricted>>()
  useEffect(() => {
    let over = false
    limits ??= api.containment()
    limits.then(
      (c) => over || tell(restricted(c)),
      () => (limits = undefined), // the next file asks again
    )
    return () => {
      over = true
    }
  }, [])
  useEffect(() => {
    if (!wanted) return
    let pending = 0
    const { kind, page } = wanted
    // Who walks through a list with this on doesn't want each file opened.
    const timer = setTimeout(
      () =>
        lane.run(
          async (): Promise<Shown> => {
            const number = (pending = ++asked)
            if (kind === 'text') return { kind, text: await api.text(session, number, file.id) }
            return { kind, image: await (kind === 'page' ? api.page(session, number, file.id, page) : api.picture(session, number, file.id)) }
          },
          (what) => {
            pending = 0
            show({ of: wanted, what })
          },
          () => {
            pending = 0
            show({ of: wanted })
          },
        ),
      always ? 150 : 0,
    )
    return () => {
      clearTimeout(timer)
      lane.invalidate()
      if (pending) void api.stopPreview(pending).catch(() => {})
    }
  }, [wanted])
  const ready = !!wanted && shown.of === wanted
  const what = ready ? shown.what : undefined
  // While the next page is drawn the buttons stay, so that they keep the focus.
  const last = shown.what
  const seen = last && last.kind !== 'text' && (ready || (last.kind === 'page' && wanted?.kind === 'page')) ? last.image : undefined
  if (!kinds.length)
    return (
      <section aria-labelledby={title}>
        <h3 id={title}>Preview</h3>
        <p>This program has no preview for a file of this kind, or the file could not be read.</p>
      </section>
    )
  return (
    <section aria-labelledby={title} className="preview" aria-busy={!!wanted && !ready}>
      <h3 id={title}>Preview</h3>
      <div className="kinds">
        {kinds.map((k) => (
          <button
            key={k}
            data-key={'preview ' + k}
            aria-expanded={wanted?.kind === k}
            onClick={() => want(wanted?.kind === k ? undefined : { kind: k, page: 1 })}
          >
            {wanted?.kind === k ? 'Hide' : 'Show'} {names[k]}
          </button>
        ))}
        <label>
          <input type="checkbox" checked={always} onChange={(e) => setAlways(e.target.checked)} /> Show one for each file I open
        </label>
      </div>
      <p role="status">{!wanted ? 'The file is opened only if you ask for a preview.' : !ready ? 'Opening the file…' : says(what)}</p>
      {about && <p className={about.warn ? 'warn' : undefined}>{safe(about.text)}</p>}
      {what?.kind === 'text' && <Words t={what.text} />}
      {wanted && seen && (
        <Sight
          x={seen}
          fresh={ready}
          name={short(file.path)}
          turn={wanted.kind === 'page' ? (page) => want({ kind: 'page', page }) : undefined}
          page={wanted.page}
        />
      )}
    </section>
  )
}

// What a screen reader hears when the answer is there.
function says(what?: Shown) {
  if (!what) return 'No preview could be made. The reports may have changed, or it was stopped. Try again.'
  const x = what.kind === 'text' ? what.text : what.image
  if (x.status === 'none') return 'No preview. ' + sentence(x.why)
  const partly = what.kind === 'text' ? what.text.partial : x.status === 'partial'
  const name = what.kind === 'text' ? 'Text' : what.kind === 'page' ? 'Page ' + what.image.page : 'Picture'
  return name + ' shown' + (partly ? ', incomplete.' : '.')
}
const sentence = (s = '') => {
  const t = safe(s)
  return t && t[0].toUpperCase() + t.slice(1) + (/[.!?]$/.test(t) ? '' : '.')
}

const made = (contained: boolean) =>
  contained
    ? 'Made in a restricted process, which got a checked copy of this file in memory and no network.'
    : 'Made in an ordinary process, which has your rights.'

const compared = (how: string) =>
  how === 'content'
    ? 'The file still has the contents that were analysed.'
    : 'The file is large, so only its size was compared with the analysis. It may have changed.'

function Notes({ of }: { of: (string | false | undefined)[] }) {
  return (
    <ul className="notes">
      {of.filter(Boolean).map((x) => (
        <li key={x as string}>{x}</li>
      ))}
    </ul>
  )
}

function Sight({ x, fresh, name, page, turn }: { x: Image; fresh: boolean; name: string; page: number; turn?: (page: number) => void }) {
  const [drawn, set] = useState<'no' | 'yes' | 'failed'>('no')
  const canvas = useRef<HTMLCanvasElement>(null)
  // A canvas instead of an element for pictures: the page needs no permission to
  // load pictures, and the browser puts none into a cache of its own.
  useLayoutEffect(() => {
    const to = canvas.current
    if (!x.jpeg || !to) return
    let over = false
    set('no')
    const bytes = Uint8Array.from(atob(x.jpeg), (c) => c.charCodeAt(0))
    createImageBitmap(new Blob([bytes], { type: 'image/jpeg' })).then(
      (picture) => {
        if (!over) {
          to.width = picture.width
          to.height = picture.height
          to.getContext('2d')!.drawImage(picture, 0, 0)
          set('yes')
        }
        picture.close()
      },
      () => over || set('failed'),
    )
    return () => {
      over = true
      to.width = to.height = 0 // gives its memory back now
    }
  }, [x, fresh])
  const last = !fresh || (x.pages ? page >= x.pages : x.status === 'none')
  return (
    <>
      {turn && (x.pages !== 1 || page > 1) && (
        <div className="pager" role="group" aria-label="Pages of the document">
          <button aria-disabled={!fresh || page <= 1} onClick={() => fresh && page > 1 && turn(page - 1)}>
            Previous page
          </button>
          <button aria-disabled={last} onClick={() => last || turn(page + 1)}>
            Next page
          </button>
          <span>
            Page {page}
            {!!x.pages && ' of ' + count(x.pages)}
          </span>
        </div>
      )}
      {fresh && x.status !== 'none' && (
        <>
          {x.status === 'partial' && <p className="warn">Incomplete: {safe(x.why ?? '')}.</p>}
          {drawn === 'failed' && <p>The window could not show this picture.</p>}
          <canvas
            ref={canvas}
            data-drawn={drawn}
            hidden={drawn === 'failed'}
            role="img"
            aria-label={(turn ? `Page ${page} of ` : 'Preview of ') + safe(name) + '. What it shows is not described.'}
          />
          <Notes
            of={[
              turn
                ? 'A picture of the page, drawn from the PDF. Without the fonts of the document it can look different.'
                : `A picture made anew for this view. The one in the file has ${count(x.storedWidth ?? 0)} × ${count(x.storedHeight ?? 0)} pixels.`,
              (x.frames ?? 1) > 1 && `The file holds ${count(x.frames!)} pictures. One is shown.`,
              x.status === 'whole' && !turn && 'All of it could be read. That does not prove that it is undamaged.',
              compared(x.compared),
              made(x.contained),
            ]}
          />
        </>
      )}
    </>
  )
}

const origins: Record<string, [title: string, about: string]> = {
  stored: ['Contents of the file', 'The characters that the file holds, with any code in it. Nothing is run.'],
  extracted: ['Text from the document', 'Stored in the document. Its layout, pictures and notes may be missing here.'],
  'text-layer': [
    'Text layer of the PDF',
    'Stored in the PDF. If the pages were scanned, an earlier recognition wrote it, and it can differ from what they show.',
  ],
  fragments: ['Fragments of a damaged file', 'Parts that could still be read. This is not the document.'],
}

function Words({ t }: { t: Text }) {
  const [title, about] = origins[t.origin ?? ''] ?? ['Text', '']
  return (
    <>
      {t.status === 'text' && (
        <>
          <h4>{title}</h4>
          {t.partial && (
            <div className="warn">
              <b>Incomplete.</b> {t.limits?.map(sentence).join(' ')}
            </div>
          )}
          {t.text && <Plain label={title}>{t.text}</Plain>}
          {t.pieces && (
            <Plain label={title}>
              {t.pieces.map((p, i) => (
                <span key={i} className="piece">
                  <span className="tag">
                    Fragment {i + 1}
                    {!!p.page && `, page ${p.page}`}
                    {p.cut && ', breaks off'}
                    {p.old && ', replaced later in the file'}
                    {p.assumed && ', letters guessed'}
                  </span>
                  {p.text + '\n'}
                </span>
              ))}
            </Plain>
          )}
          <Notes
            of={[
              about,
              !!t.leftOut &&
                `${count(t.leftOut)} ${t.leftOut === 1 ? 'character was' : 'characters were'} left out that show nothing or change the direction of text.`,
              compared(t.compared),
              made(t.contained),
            ]}
          />
        </>
      )}
      {!!t.recognised?.length && (
        <>
          <h4>Recognised by the scan (OCR)</h4>
          <Plain label="Recognised text">
            {t.recognised.map((r, i) => (
              <span key={i} className="piece">
                {!!r.page && <span className="tag">Page {r.page}</span>}
                {r.text + '\n'}
              </span>
            ))}
          </Plain>
          <Notes of={['Read from pictures of text during the scan and kept in the report. Any word of it can be wrong.']} />
        </>
      )}
    </>
  )
}

// Text of a file is never anything but text. The box can be scrolled by key.
function Plain({ label, children }: { label: string; children: ReactNode }) {
  return (
    <pre tabIndex={0} role="region" aria-label={label} dir="auto">
      {children}
    </pre>
  )
}
