import { createContext, useContext, useEffect, useId, useLayoutEffect, useRef, useState, type ReactNode } from 'react'
import { Chip, FileName, Fold } from './parts.tsx'
import { Latest, count, safe, short } from './state.ts'
import type { Adapter, FileRow, Image, Text } from './state.ts'
import { useLimits } from './taste.tsx'

// Whether each file that is opened shows its preview at once. Kept for this
// review only, and off at first: a preview opens the file.
export const AsIGo = createContext<[boolean, (on: boolean) => void]>([false, () => {}])

// Numbers of all previews, for the bridge: only the newest counts.
let asked = 0

type Kind = 'picture' | 'text' | 'page'
const names: Record<Kind, string> = { picture: 'Image', text: 'Text', page: 'Page' }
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
  const about = useLimits(api)
  const [tall, grow] = useState(false)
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
      <section aria-labelledby={title} className="preview">
        <h3 id={title}>Preview</h3>
        <p className="muted">None for this kind of file, or the file could not be read.</p>
      </section>
    )
  const told = !wanted ? '' : !ready ? 'Opening the file…' : says(what)
  const some = ready && what && (what.kind === 'text' ? what.text.status === 'text' || !!what.text.recognised?.length : what.image.status !== 'none')
  return (
    <section aria-labelledby={title} className="preview" aria-busy={!!wanted && !ready}>
      <div className="does">
        <h3 id={title}>Preview</h3>
        {kinds.map((k) => (
          <button key={k} data-key={'preview ' + k} aria-pressed={wanted?.kind === k} onClick={() => want(wanted?.kind === k ? undefined : { kind: k, page: 1 })}>
            {names[k]}
          </button>
        ))}
        {wanted && (
          <button aria-pressed={tall} onClick={() => grow(!tall)}>
            Expand
          </button>
        )}
        <label>
          <input type="checkbox" checked={always} onChange={(e) => setAlways(e.target.checked)} /> Open automatically
        </label>
      </div>
      {!wanted && <p className="muted">{always ? 'Hidden for this file.' : 'Opens the file only when you choose one.'}</p>}
      {about?.warn && <p className="warn">{safe(about.text)}</p>}
      {/* A failure is for everyone. That it worked can be seen. */}
      <p role="status" className={!told ? undefined : some ? 'hide' : ready ? 'doubt' : 'muted'}>
        {told}
      </p>
      {what?.kind === 'text' && <Words t={what.text} tall={tall} />}
      {wanted && seen && (
        <Sight
          x={seen}
          fresh={ready}
          name={short(file.path)}
          tall={tall}
         
          turn={wanted.kind === 'page' ? (page) => want({ kind: 'page', page }) : undefined}
          page={wanted.page}
          known={file.damage}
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
  const name = what.kind === 'text' ? 'Text' : what.kind === 'page' ? 'Page ' + what.image.page : 'Image'
  return name + ' shown' + (partly ? ', incomplete.' : '.')
}
const sentence = (s = '') => {
  const t = safe(s)
  return t && t[0].toUpperCase() + t.slice(1) + (/[.!?]$/.test(t) ? '' : '.')
}

const made = (contained: boolean) =>
  contained
    ? 'Made by a restricted process, which got a checked copy of this file in memory and no network.'
    : 'Made by a separate process with your permissions, not contained.'

// Whether the file is still the one that was analysed, as far as it was compared.
const Checked = ({ how }: { how: string }) =>
  how === 'content' ? (
    <Chip tone="good" title="Its contents equal those that were analysed">
      Unchanged since analysis
    </Chip>
  ) : (
    <Chip tone="warn" title="The file is large, so only its size was compared">
      Only the size was checked
    </Chip>
  )
const compared = (how: string) =>
  how === 'content' ? 'Its contents equal those that were analysed.' : 'The file is large, so only its size was compared with the analysis. It may have changed.'

// What is worth knowing about this preview, for who wants it.
function About({ of }: { of: (string | false | undefined)[] }) {
  return (
    <Fold title="About this preview">
      <ul>
        {of.filter(Boolean).map((x) => (
          <li key={x as string}>{x}</li>
        ))}
      </ul>
    </Fold>
  )
}

function Sight({ x, fresh, name, tall, known, page, turn }: { x: Image; fresh: boolean; name: string; tall: boolean; known?: string; page: number; turn?: (page: number) => void }) {
  const [canvas, drawn] = useDrawn(x.jpeg, fresh)
  const last = !fresh || (x.pages ? page >= x.pages : x.status === 'none')
  const some = fresh && x.status !== 'none'
  return (
    <>
      <div className="chips">
        {turn && (x.pages !== 1 || page > 1) && (
          <div className="pager" role="group" aria-label="Pages of the document">
            <button aria-label="Previous page" aria-disabled={!fresh || page <= 1} onClick={() => fresh && page > 1 && turn(page - 1)}>
              Previous
            </button>
            <button aria-label="Next page" aria-disabled={last} onClick={() => last || turn(page + 1)}>
              Next
            </button>
            <span>
              Page {page}
              {!!x.pages && ' of ' + count(x.pages)}
            </span>
          </div>
        )}
        {some && (
          <>
            <span>{turn ? 'Rendered document page' : 'Image'}</span>
            {x.status === 'partial' && <Chip tone="warn">Incomplete</Chip>}
            <Checked how={x.compared} />
          </>
        )}
      </div>
      {some && (
        <>
          {/* The details above say what is known of the damage, and once is enough. */}
          {x.status === 'partial' && x.why !== known && <p className="doubt">{sentence(x.why)}</p>}
          {(x.frames ?? 1) > 1 && <p>The file holds {count(x.frames!)} images. One is shown.</p>}
          {drawn === 'failed' && <p className="doubt">The window could not show this image.</p>}
          <div className={tall ? 'stage tall' : 'stage'} hidden={drawn === 'failed'}>
            <canvas ref={canvas} data-drawn={drawn} role="img" aria-label={(turn ? `Page ${page} of ` : 'Preview of ') + safe(name) + '. What it shows is not described.'} />
          </div>
          <About
            of={[
              turn
                ? 'A picture of the page, drawn from the PDF. Without the fonts of the document it can look different.'
                : `Drawn anew and made smaller for this view. The one in the file has ${count(x.storedWidth ?? 0)} × ${count(x.storedHeight ?? 0)} pixels.`,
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

// Draws a picture that the bridge made. A canvas instead of an element for
// pictures: the page needs no permission to load pictures, and the browser puts
// none into a cache of its own.
function useDrawn(jpeg: string | null | undefined, fresh = true) {
  const [drawn, set] = useState<'no' | 'yes' | 'failed'>('no')
  const canvas = useRef<HTMLCanvasElement>(null)
  useLayoutEffect(() => {
    const to = canvas.current
    if (!jpeg || !to) return
    let over = false
    set('no')
    const bytes = Uint8Array.from(atob(jpeg), (c) => c.charCodeAt(0))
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
  }, [jpeg, fresh])
  return [canvas, drawn] as const
}

// Small pictures of the files on one page of a collection. A person asks for
// them each time, as each one opens a file. They are made one after another by
// the same restricted way as a preview, and end with the page. Nothing is kept.
export function Thumbnails({ api, session, files, open }: { api: Adapter; session: number; files: FileRow[]; open: (f: FileRow) => void }) {
  const [on, set] = useState(false)
  const [got, add] = useState<Record<string, Image | null>>({})
  useEffect(() => {
    if (!on) return
    let over = false
    let pending = 0
    void (async () => {
      for (const f of files) {
        if (over) return
        let image: Image | null = null
        try {
          image = await api.thumbnail(session, (pending = ++asked), f.id)
        } catch {}
        pending = 0
        if (!over) add((x) => ({ ...x, [f.id]: image }))
      }
    })()
    return () => {
      over = true
      if (pending) void api.stopPreview(pending).catch(() => {})
      add({})
    }
  }, [on])
  const done = Object.keys(got).length
  return (
    <div aria-busy={on && done < files.length}>
      <div className="does">
        <button data-key="thumbnails" aria-pressed={on} onClick={() => set(!on)}>
          {on ? 'Hide thumbnails' : 'Show thumbnails'}
        </button>
        <span role="status" className="muted">
          {!on ? `Opens ${count(files.length)} image files` : done < files.length ? 'Loading thumbnails…' : 'Thumbnails shown'}
        </span>
      </div>
      {on && (
        <ul className="thumbs">
          {files.map((f) => (
            <li key={f.id}>
              <Thumbnail f={f} image={got[f.id]} open={() => open(f)} />
            </li>
          ))}
        </ul>
      )}
    </div>
  )
}
function Thumbnail({ f, image, open }: { f: FileRow; image?: Image | null; open: () => void }) {
  const [canvas] = useDrawn(image?.jpeg)
  return (
    <button onClick={open} title={safe(image?.status === 'none' ? (image.why ?? '') : f.path)}>
      {image?.jpeg ? <canvas ref={canvas} aria-hidden="true" /> : <span className="empty">{image === undefined ? '…' : 'No preview'}</span>}
      {image?.status === 'partial' && 'Incomplete: '}
      {image?.jpeg && image.compared !== 'content' && 'Not verified: '}
      <FileName path={f.path} plain />
    </button>
  )
}

const origins: Record<string, [title: string, about: string]> = {
  stored: ['File contents', 'The characters that the file holds, with any code in it. Nothing is run.'],
  extracted: ['Extracted text', 'Stored in the document. Its layout, pictures and notes may be missing here.'],
  'text-layer': [
    'Embedded text',
    'Stored in the PDF. If the pages were scanned, an earlier recognition wrote it, and it can differ from what they show.',
  ],
  fragments: ['Recovered fragments', 'Parts of a damaged file that could still be read. This is not the document.'],
}

function Words({ t, tall }: { t: Text; tall: boolean }) {
  const [title, about] = origins[t.origin ?? ''] ?? ['Text', '']
  return (
    <>
      {t.status === 'text' && (
        <>
          <div className="chips">
            <span>{title}</span>
            {t.partial && <Chip tone="warn">Partial content</Chip>}
            <Checked how={t.compared} />
          </div>
          {t.partial && <p className="doubt">{t.limits?.map(sentence).join(' ')}</p>}
          {t.text && (
            <Plain label={title} tall={tall} short={t.text.length < 700 && t.text.split('\n').length < 9}>
              {t.text}
            </Plain>
          )}
          {t.pieces && (
            <Plain label={title} tall={tall}>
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
          <About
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
          <div className="chips">
            <span>OCR text</span>
            <Chip tone="warn">Any word can be wrong</Chip>
          </div>
          <Plain label="OCR text" tall={tall}>
            {t.recognised.map((r, i) => (
              <span key={i} className="piece">
                {!!r.page && <span className="tag">Page {r.page}</span>}
                {r.text + '\n'}
              </span>
            ))}
          </Plain>
          <p className="muted">Recognised during the analysis and kept in the report.</p>
        </>
      )}
    </>
  )
}

// Text of a file is never anything but text. The box can be scrolled by key.
function Plain({ label, tall, short, children }: { label: string; tall: boolean; short?: boolean; children: ReactNode }) {
  return (
    <div className={tall ? 'stage tall' : short ? 'stage short' : 'stage'}>
      <pre tabIndex={0} role="region" aria-label={label} dir="auto">
        {children}
      </pre>
    </div>
  )
}
