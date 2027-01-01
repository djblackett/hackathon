// Drives the real page from inside the window and measures each stage. Built
// into the measurement program only, see measure.go. The result holds numbers
// and the words below, and nothing of the review.
// @ts-ignore: the program serves it
import { Call } from '/wails/runtime.js'
import { trace, type Stage } from './trace.ts'
import './main.tsx'

type Times = Record<string, number>
const probe = (name: string, ...args: unknown[]) => Call.ByName('main.Probe.' + name, ...args)
// A hidden page gets its timers once a second, and answers of Go at once.
const sleep = (ms: number): Promise<unknown> => (document.hidden ? probe('Nap', ms) : new Promise((done) => setTimeout(done, ms)))
const now = () => performance.timeOrigin + performance.now()
// The first task after a frame was made runs when its pixels are on their way.
const painted = () =>
  new Promise<number>((done, fail) => {
    if (document.hidden && mayHide) return done(now())
    setTimeout(() => fail(Error('nothing was painted, is the window covered?')), 5000)
    requestAnimationFrame(() => {
      const c = new MessageChannel()
      c.port1.onmessage = () => done(now())
      c.port2.postMessage(0)
    })
  })
const find = <T extends Element>(what: string) => document.querySelector<T>(what)!
async function until<T>(what: () => T | undefined | false | null, most = 20000): Promise<T> {
  for (const end = now() + most; now() < end; await sleep(5)) {
    const x = what()
    if (x) return x
  }
  throw Error('nothing came')
}

let step = ''
let mayHide = false // a minimised window paints nothing, which memory doesn't need
let marks: Partial<Record<Stage, number>> = {}
let committed: (at: Required<typeof marks>) => void = () => {}
trace.mark = (stage) => {
  marks[stage] = now()
  // A view that has just appeared may load more, which is not counted.
  if (stage === 'commit') committed({ ...marks } as Required<typeof marks>)
}

let ahead = 0 // of the page's clock before the clock of Go
async function clocks() {
  const calls: number[] = []
  let best = Infinity
  for (let i = 0; i < 60; i++) {
    const a = now()
    const go = await probe('Now')
    const b = now()
    calls.push(b - a)
    if (b - a < best) {
      best = b - a
      ahead = (a + b) / 2 - go
    }
  }
  return calls
}

// One interaction, from the event to the frame that shows its result. One that
// takes several events returns the time of the last.
type Act = (i: number) => void | Promise<number>
async function once(act: () => void | Promise<number>): Promise<Times> {
  await probe('Calls')
  marks = {}
  const done = new Promise<Required<typeof marks>>((ok) => (committed = ok))
  const first = now()
  const begin = (await act()) ?? first
  const m = await Promise.race([done, sleep(6000).then(() => Promise.reject(Error('no commit')))])
  const visible = await painted()
  const at = (n: number) => n + ahead
  const calls: { Arrived: number; Began: number; Ended: number; Written: number }[] = await probe('Calls')
  const go = calls.find((c) => at(c.Arrived) > m.dispatch - 3)!
  return {
    wait: m.dispatch - begin, // debounce and rendering before the call
    there: at(go.Arrived) - m.dispatch,
    bind: go.Began - go.Arrived,
    engine: go.Ended - go.Began,
    write: go.Written - go.Ended, // JSON and handing it over
    back: m.response - at(go.Written), // delivery and parsing
    commit: m.commit - m.response,
    paint: visible - m.commit,
    submitted: visible - m.dispatch, // without the debounce
    total: visible - begin,
  }
}
async function many(n: number, act: Act, rest = 30) {
  step = String(act).slice(0, 80)
  const all: Times[] = []
  for (let i = 0; i < n; i++) {
    all.push(await once(() => act(i)))
    await sleep(rest)
  }
  return all
}

function enter(x: HTMLInputElement | HTMLSelectElement, value: string) {
  Object.getOwnPropertyDescriptor(Object.getPrototypeOf(x), 'value')!.set!.call(x, value)
  x.dispatchEvent(new Event(x instanceof HTMLInputElement ? 'input' : 'change', { bubbles: true }))
}
const search = (text: string) => enter(find('input[type=search]'), text)
const view = () => find('.view:not([hidden])') ?? document.body
const button = (text: string, within: ParentNode = document) =>
  [...within.querySelectorAll('button')].find((b) => b.textContent!.trim().startsWith(text))!
const row = (n: number) => view().querySelector<HTMLElement>(`tbody tr:nth-child(${n}) button`)!
const words = ['number 7', 'f0000', 'pdf', 'invoice', 'disk-1', 'no such file', 'folder-00', 'report-1']

async function open(): Promise<Times> {
  const go = await until(() => !button('Open').disabled && button('Open'))
  marks = {}
  const done = new Promise<unknown>((ok) => (committed = ok))
  const begin = now()
  go.click()
  let listed = false
  done.then(() => (listed = true))
  await until(() => listed || document.querySelector('[role=alert]'), 60000)
  if (!listed) throw Error('the review was refused')
  return { listed: marks.dispatch! - begin, visible: (await painted()) - begin }
}
async function close() {
  button('Close').click()
  await until(() => button('Open') && !button('Open').disabled)
}
async function memory(phase: string, settle = false) {
  step = phase
  await sleep(1200)
  const heap = (performance as { memory?: { usedJSHeapSize: number } }).memory?.usedJSHeapSize
  return { phase, hidden: document.hidden, page: heap && heap / 2 ** 20, elements: document.querySelectorAll('*').length, ...(await probe('Memory', settle)) }
}

async function run() {
  await until(() => button('Open'))
  await painted()
  const out: Record<string, unknown> = { ready: now() - (await probe('Started')), calls: await clocks(), clockAhead: ahead }
  const folders: number = await probe('Folders')
  if ((await probe('Mode')) === 'memory') return { ...out, memories: await memories() }
  if ((await probe('Mode')) === 'cycles') return { ...out, memories: await cycles(12, 4) }
  if ((await probe('Mode')) === 'many') return { ...out, memories: await cycles(60, 10) }
  const reviews = []
  for (let f = 0; f < folders; f++) {
    reviews.push({ open: await open(), ...(await interactions()) })
    await close()
  }
  return { ...out, reviews }
}

async function interactions() {
  const r: Record<string, Times[]> = {}
  await clocks()
  r.search = await many(24, (i) => search(words[i % words.length]))
  // Six letters, 60 ms apart. The clock starts at the last one.
  r.rapid = await many(8, async (i) => {
    const word = ['report', 'folder'][i % 2]
    let last = 0
    for (let n = 1; n <= word.length; n++) {
      if (n > 1) await sleep(60)
      last = now()
      search(word.slice(0, n))
    }
    return last
  })
  await once(() => search(''))
  r.sort = await many(16, (i) => find<HTMLElement>(`thead th:nth-child(${1 + (i >> 1) % 4}) button`).click())
  r.filter = await many(15, (i) => enter(find('.toolbar select'), ['Damage reported', 'With copies', 'All files', 'Incomplete reading', 'No proposal'][i % 5]))
  await once(() => enter(find('.toolbar select'), 'All files'))
  r.page = await many(16, () => button('Next').click())
  r.select = await many(16, (i) => row(2 + i).click())
  await settled()
  const hub: string = await probe('Word')
  if (hub) await related(r, hub)
  return r
}

// Everything that a view loads after its first answer.
async function settled() {
  await sleep(50)
  await until(() => !view().querySelector('[aria-busy=true]') && !/Loading/.test(view().textContent!))
}
// Presses a number in a pager and goes there.
function jump(pager: ParentNode, n: number) {
  enter(pager.querySelector('.pager input')!, String(n))
  button('Go', pager.querySelector('.pager')!).click()
}

// The file with the most relations and the largest group of equal files.
async function related(r: Record<string, Times[]>, hub: string) {
  const pane = () => view().querySelector('aside')!
  step = 'hub'
  await once(() => search(hub))
  r.hub = []
  r.relation = []
  for (let i = 0; i < 8; i++) {
    r.hub.push(await once(() => row(1).click()))
    await settled()
    const links = button('Evidence', pane())
    r.relation.push(await once(() => links.click()))
    await settled()
    await once(() => button('Back to', pane()).click())
    await settled()
    button('Files').click()
    await once(() => search(''))
    await once(() => row(2).click())
    await settled()
    await once(() => search(hub))
  }
  await once(() => row(1).click())
  await settled()
  r.relations = await many(12, (i) => jump(button('Evidence', pane()).closest('section')!, 11 + ((i * 30) % 90)))
  step = 'walk'
  // From file to relation to file, as fast as the pane allows.
  r.walk = []
  for (let i = 0; i < 12; i++) {
    await settled()
    const to = [...pane().querySelectorAll<HTMLElement>('.links .to')].at(-1)!
    r.walk.push(await once(() => to.click()))
  }
  await once(() => button('Exact duplicates').click())
  r.groups = await many(12, (i) => button(i % 4 < 2 ? 'Next' : 'Previous', view()).click())
  r.group = await many(12, (i) => row(1 + ((i * 7) % 40)).click())
  await once(() => row(1).click())
  r.members = await many(12, (i) => jump(pane(), 26 + ((i * 25) % 75)))
  button('Files').click()
}

async function memories() {
  mayHide = true
  const all = [await memory('idle')]
  await open()
  all.push(await memory('open'))
  for (const x of words) await once(() => search(x))
  all.push(await memory('searched'))
  await close()
  all.push(await memory('closed'), await memory('closed, settled', true))
  return all
}

async function cycles(n: number, every: number) {
  mayHide = true
  const all = []
  for (let i = 1; i <= n; i++) {
    await open()
    await close()
    if (i === 1 || i % every === 0) all.push(await memory('closed ' + i + ' times', true))
  }
  return all
}
run()
  .catch((e) => ({ failed: String(e.message), step, hidden: document.hidden }))
  .then((x) => probe('Finish', { ...x, agent: navigator.userAgent, scale: devicePixelRatio }))
