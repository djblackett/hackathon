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
const view = () => find('.view:not([hidden])') ?? document.body
const inView = <T extends Element>(what: string) => view().querySelector<T>(what)!
const search = (text: string) => enter(inView('input[type=search]'), text)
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
  if ((await probe('Mode')) === 'previews') return { ...out, ...(await previews()) }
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
  await settled()
  r.files = [await once(() => button('Files').click())] // the first look at each view
  await settled()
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
  r.sort = await many(16, (i) => inView<HTMLElement>(`thead th:nth-child(${1 + (i >> 1) % 4}) button`).click())
  r.filter = await many(15, (i) => enter(inView('.toolbar select'), ['Damage reported', 'With copies', 'All files', 'Incomplete reading', 'No proposal'][i % 5]))
  await once(() => enter(inView('.toolbar select'), 'All files'))
  r.page = await many(16, () => button('Next', view()).click())
  r.select = await many(16, (i) => row(2 + i).click())
  await settled()
  const hub: string = await probe('Word')
  if (hub) await related(r, hub)
  await settled()
  if (!hub) return r
  await groups(r, 'Versions', 'versions')
  await groups(r, 'Collections', 'collections')
  await between(r)
  return r
}

// From the event to the frame that shows the result, if nothing is asked.
async function shown(act: () => void): Promise<Times> {
  const begin = now()
  act()
  return { total: (await painted()) - begin }
}

// Versions or collections: the list, the largest one and its members.
async function groups(r: Record<string, Times[]>, name: string, key: string) {
  const pane = () => view().querySelector('aside')!
  step = key
  r[key] = [await once(() => button(name).click())]
  await settled()
  const select = view().querySelectorAll<HTMLSelectElement>('.toolbar select')
  if (select.length > 1) await once(() => enter(select[0], '')) // all kinds
  await settled()
  r[key + 'Search'] = await many(16, (i) => search(words[i % words.length]))
  await once(() => search(''))
  const choices = [...select[select.length - 1].options].map((o) => o.value)
  r[key + 'Filter'] = await many(15, (i) => enter(select[select.length - 1], choices[(i + 1) % choices.length]))
  if (select[select.length - 1].value !== choices[0]) await once(() => enter(select[select.length - 1], choices[0]))
  const sort = () => [...view().querySelectorAll('thead button')].find((b) => /^(Documents|Files)/.test(b.textContent!)) as HTMLElement
  r[key + 'Sort'] = await many(15, () => sort().click())
  if (view().querySelector('th[aria-sort=ascending]')) await once(() => sort().click())
  r[key + 'Page'] = await many(12, (i) => button(i % 4 < 2 ? 'Next' : 'Previous', view()).click())
  await settled()
  const large = key === 'collections' ? 2 : 1 // the largest collection is the one of equal files
  r[key + 'Large'] = []
  for (let i = 0; i < 10; i++) {
    r[key + 'Large'].push(await once(() => row(large).click()))
    await settled()
    await once(() => row(5 + i).click())
    await settled()
  }
  await once(() => row(large).click())
  await settled()
  const turns = [...pane().querySelectorAll('.turn')]
  if (turns.length) r[key + 'Members'] = await many(12, (i) => jump(pane().querySelector('.turn')!, 26 + ((i * 25) % 75)))
}

// From one view to the other and back.
async function between(r: Record<string, Times[]>) {
  step = 'between'
  const pane = () => view().querySelector('aside')!
  const names = ['Overview', 'Files', 'Exact duplicates', 'Versions', 'Collections']
  r.switch = []
  for (let i = 0; i < 25; i++) {
    r.switch.push(await shown(() => button(names[i % 5], find('nav')).click()))
    await sleep(20)
  }
  r.listMembers = []
  r.backFromMembers = []
  for (let i = 0; i < 8; i++) {
    button('Versions', find('nav')).click()
    await settled()
    r.listMembers.push(await once(() => button('List them', pane()).click()))
    await settled()
    r.backFromMembers.push(await shown(() => button('Back to', find('nav')).click()))
    await settled()
  }
  r.fromOverview = []
  for (let i = 0; i < 12; i++) {
    button('Overview', find('nav')).click()
    await sleep(50)
    const numbers = [...view().querySelectorAll<HTMLElement>('.cards li button')].filter((b) => /(without a proposal|with damage|files in them|related to others)$/.test(b.textContent!))
    r.fromOverview.push(await once(() => numbers[i % numbers.length].click()))
    await settled()
  }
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
  await settled()
  await once(() => button('Files').click())
  for (const x of words) await once(() => search(x))
  all.push(await memory('searched'))
  await once(() => search(''))
  // Each view, its largest entries, and the way between them, many times.
  const names = ['Files', 'Versions', 'Collections', 'Exact duplicates', 'Overview']
  for (let round = 1; round <= 30; round++) {
    for (const x of names) {
      button(x, find('nav')).click()
      await settled()
      if (x === 'Overview' || !row(1)) continue
      await once(() => row(1 + (round % 40)).click())
      await settled()
    }
    if (round % 10 === 0) all.push(await memory(`browsed ${round * names.length} views`, round === 30))
  }
  await close()
  all.push(await memory('closed'), await memory('closed, settled', true))
  return all
}

// Previews of the real files that fixture -sources writes.
async function previews() {
  const long = (await probe('Word')) === 'long' // shows one picture hundreds of times
  const r: Record<string, Times[]> = {}
  const memories: unknown[] = []
  const opened = await open()
  await once(() => button('Files').click())
  await settled()
  const pane = () => view().querySelector('aside')!
  const look = async (name: string) => {
    if (inView<HTMLInputElement>('input[type=search]').value !== name) await once(() => search(name))
    await settled()
    row(1).click()
    await until(() => pane() && /Evidence loaded/.test(pane().textContent!) && pane().querySelector('h2')!.textContent!.includes(name))
  }
  // From the press to the frame with the result.
  const show = async (what: string) => {
    const begin = now()
    button('Show ' + what, pane()).click()
    await until(() => (what === 'text' ? pane().querySelector('pre') : pane().querySelector('canvas[data-drawn=yes]')))
    return { total: (await painted()) - begin }
  }
  memories.push(await memory('before previews'))
  if (long) {
    step = 'long'
    await look('shot-00')
    for (let i = 1; i <= 480; i++) {
      await show('picture')
      button('Hide', pane()).click()
      await sleep(10)
      if (i % 80 === 0) memories.push(await memory(`showed ${i} pictures`, i === 480))
    }
    await close()
    memories.push(await memory('closed, settled', true))
    return { memories }
  }
  for (const [key, name, what, n] of [
    ['picture320', 'picture.txt', 'picture', 15],
    ['picture12M', 'holiday.jpg', 'picture', 10],
    ['picture99M', 'poster.jpg', 'picture', 3],
    ['textShort', 'notes.txt', 'text', 15],
    ['textLong', 'long.txt', 'text', 10],
    ['textFragments', 'survey-cut.pdf', 'text', 10],
  ] as const) {
    step = key
    await look(name)
    r[key] = []
    for (let i = 0; i < n; i++) {
      r[key].push(await show(what))
      button('Hide', pane()).click()
      await sleep(50)
    }
  }
  memories.push(await memory('after single previews'))
  // The largest picture is given up for another file.
  step = 'givenUp'
  r.givenUp = []
  for (let i = 0; i < 6; i++) {
    await look('poster.jpg')
    button('Show picture', pane()).click()
    await sleep(150 + 100 * i)
    button('Hide', pane()).click()
    button('Show text', pane()).click()
    const begin = now()
    await until(() => /No preview|Text shown/.test(pane().querySelector('.preview [role=status]')!.textContent!))
    r.givenUp.push({ total: now() - begin })
  }
  memories.push(await memory('after giving up'))
  step = 'roll'
  await look('shot-00')
  pane().querySelector<HTMLInputElement>('input[type=checkbox]')!.click()
  await once(() => search('shot-'))
  await settled()
  r.roll = []
  for (let round = 1; round <= 3; round++) {
    for (let i = 1; i <= 40; i++) {
      const begin = now()
      row(i).click()
      if (i % 2) {
        await sleep(60)
        continue
      }
      await until(() => pane().querySelector('h2')!.textContent!.includes('shot-' + String(i - 1).padStart(2, '0')) && pane().querySelector('canvas[data-drawn=yes]'))
      r.roll.push({ total: (await painted()) - begin })
    }
    memories.push(await memory(`walked through ${round * 40} pictures`, round === 3))
  }
  await close()
  memories.push(await memory('closed, settled', true))
  return { reviews: [{ open: opened, ...r }], memories }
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
