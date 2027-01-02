import { createContext, useContext, useEffect, useRef, useState, type ReactNode } from 'react'
import { restricted, zooms } from './state.ts'
import type { Adapter, Containment, Desk, Interface, View, ViewStyle } from './state.ts'

// How a person likes the window to look. The bridge checks and stores it, and
// nothing about files is in it.
export interface Taste {
  look: Interface
  change: (patch: Partial<Interface>) => void
  view: (view: View, patch: ViewStyle) => void
  reset: () => void
  resets: number // how often a person went back to the usual settings
}
const Context = createContext<Taste | null>(null)
export const useTaste = () => useContext(Context)!

const soon = 300 // ms; a column that is dragged is not stored at every step

export function Tasteful({ desk, first, children, trouble }: { desk: Desk; first: Interface; children: ReactNode; trouble: (reason: unknown) => void }) {
  const [look, set] = useState(first)
  const [resets, count] = useState(0)
  const now = useRef(look)
  const timer = useRef<ReturnType<typeof setTimeout>>(undefined)
  const keep = () => {
    if (!timer.current) return
    clearTimeout(timer.current)
    timer.current = undefined
    desk.keepInterface(now.current).catch(trouble)
  }
  const change = (patch: Partial<Interface>) => {
    now.current = { ...now.current, ...patch }
    set(now.current)
    clearTimeout(timer.current)
    timer.current = setTimeout(keep, patch.appearance ? 0 : soon)
  }
  useEffect(() => {
    addEventListener('pagehide', keep)
    return () => removeEventListener('pagehide', keep)
  }, [])
  useEffect(() => {
    const root = document.documentElement
    // Without a choice the style sheet follows the system, also while it changes.
    if (look.appearance === 'light' || look.appearance === 'dark') root.dataset.theme = look.appearance
    else delete root.dataset.theme
  }, [look.appearance])
  useEffect(() => {
    document.documentElement.style.setProperty('zoom', String(look.zoom))
    document.documentElement.style.setProperty('--zoom', String(look.zoom))
  }, [look.zoom])
  const value: Taste = {
    look,
    change,
    view: (view, patch) => change({ views: { ...now.current.views, [view]: { ...now.current.views?.[view], ...patch } } }),
    reset: () => {
      clearTimeout(timer.current)
      timer.current = undefined
      desk.resetInterface().then((x) => {
        now.current = x
        set(x)
        count((n) => n + 1)
      }, trouble)
    },
    resets,
  }
  return <Context value={value}>{children}</Context>
}

// Asked once, as the answer starts a process.
let limits: Promise<Containment> | undefined
export function useLimits(api: Adapter) {
  const [about, tell] = useState<ReturnType<typeof restricted>>()
  useEffect(() => {
    let over = false
    limits ??= api.containment()
    limits.then(
      (c) => over || tell(restricted(c)),
      () => (limits = undefined), // the next one asks again
    )
    return () => {
      over = true
    }
  }, [api])
  return about
}

const appearances = [
  ['system', 'System', 'Follows Windows'],
  ['light', 'Light', ''],
  ['dark', 'Dark', ''],
] as const

// Everything that is the same for the whole window, and what is true of every
// preview and analysis, so that it isn't repeated at each file.
export function SettingsDialog({ api, close }: { api: Adapter; close: () => void }) {
  const box = useRef<HTMLDialogElement>(null)
  const { look, change, reset } = useTaste()
  const [done, tell] = useState('')
  const about = useLimits(api)
  useEffect(() => box.current!.showModal(), [])
  const at = zooms.indexOf(look.zoom)
  return (
    <dialog ref={box} className="settings" aria-labelledby="settings" onClose={close}>
      <h2 id="settings">Settings</h2>
      <fieldset className="segments">
        <legend>Appearance</legend>
        {appearances.map(([value, title, hint]) => (
          <label key={value} title={hint || undefined}>
            <input type="radio" name="appearance" checked={look.appearance === value} onChange={() => change({ appearance: value })} />
            <span>{title}</span>
          </label>
        ))}
      </fieldset>
      <div className="row" role="group" aria-label="Text size">
        <b>Text size</b>
        <button aria-label="Smaller text" disabled={at === 0} onClick={() => change({ zoom: zooms[at - 1] ?? 1 })}>
          −
        </button>
        <span role="status">{Math.round(look.zoom * 100)} %</span>
        <button aria-label="Larger text" disabled={at === zooms.length - 1} onClick={() => change({ zoom: zooms[at + 1] ?? 1 })}>
          +
        </button>
      </div>
      <div className="row">
        <button
          onClick={() => {
            reset()
            tell('Default interface settings restored.')
          }}
        >
          Restore default interface settings
        </button>
        <span role="status" className="muted">
          {done}
        </span>
      </div>
      <h3>Security and privacy</h3>
      <ul className="plain">
        <li className={about?.warn ? 'warn' : undefined}>
          <b>Previews.</b> {about?.text ?? 'Checking how previews are made…'} A file is opened only when you ask for its preview.
        </li>
        <li>
          <b>Analysis.</b> The processes that read files during an analysis are not contained. They have your permissions, so analyse only files that you
          trust.
        </li>
        <li>
          <b>Results.</b> Reports hold names, paths and text of your files and stay until you delete them.
        </li>
        <li>
          <b>Network.</b> File review makes no connection of its own, except to folders on other computers that you choose. Microsoft WebView2, which draws this window, can contact Microsoft.
        </li>
      </ul>
      <div className="does">
        <button className="primary" onClick={() => box.current!.close()}>
          Done
        </button>
      </div>
    </dialog>
  )
}
