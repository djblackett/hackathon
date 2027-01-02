import test from 'node:test'
import assert from 'node:assert/strict'
import { back, cares, findings, format, inside, reordered, starting, where, collectionQuery, go, Latest, initial, initialCollections, leave, own, pageOf, phrase, restricted, place, query, reading, safe, short, size, slots, visit, type Trip, zoom } from './state.ts'

test('rapid changes discard late successes, errors and closed workspace results', async () => {
  const lane = new Latest()
  const results: number[] = []
  const send = (p: Promise<number>) =>
    lane.run(
      () => p,
      (x) => results.push(x),
      () => results.push(-1),
    )
  const slow = Promise.withResolvers<number>()
  const old = send(slow.promise)
  const failure = send(Promise.reject())
  await send(Promise.resolve(2))
  slow.resolve(1)
  await Promise.all([old, failure])
  const pending = send(Promise.resolve(3))
  lane.invalidate()
  await pending
  assert.deepEqual(results, [2])
})
test('page boundaries and report text', () => {
  assert.deepEqual(query({ ...initial, offset: 50, filter: 'Incomplete reading' }), {
    offset: 50,
    limit: 50,
    text: '',
    sort: 'path',
    descending: false,
    notRead: true,
  })
  assert.deepEqual(query({ ...initial, only: { label: 'x', query: { family: 'versions-1' } } }).family, 'versions-1')
  assert.equal(safe('é\u202eexe'), 'é[U+202e]exe')
})
test('a result leads to its page, and nonsense to the nearest one', () => {
  assert.deepEqual(pageOf(1, 200, 50), { offset: 0, row: 0 })
  assert.deepEqual(pageOf(50, 200, 50), { offset: 0, row: 49 })
  assert.deepEqual(pageOf(51, 200, 50), { offset: 50, row: 0 })
  assert.deepEqual(pageOf(99999, 101, 50), { offset: 100, row: 0 })
  for (const n of [0, -5, NaN]) assert.deepEqual(pageOf(n, 200, 50), { offset: 0, row: 0 })
  assert.deepEqual(pageOf(3, 0, 50), { offset: 0, row: 0 })
})
test('the trail leads back to what was left, and does not grow for ever', () => {
  const a = place('file', 'a', 'a')
  a.offsets.copy = 20
  a.focus = 'link relation-1'
  let trail = go([a], place('link', 'relation-1', 'x', 'a'))
  assert.equal(trail.length, 2)
  trail = back(trail)
  assert.equal(trail[0], a)
  assert.equal(trail[0].offsets.copy, 20)
  for (let i = 0; i < 200; i++) trail = go(trail, place('file', String(i), ''))
  assert.equal(trail.length, 50)
  assert.equal(trail.at(-1)!.id, '199')
})
test('relations read right from both sides, and unknown ones are not hidden', () => {
  assert.equal(phrase('holds', 'from'), 'contains')
  assert.equal(phrase('holds', 'to'), 'is contained in')
  assert.match(phrase('refers-to', 'candidate'), /one of several/)
  assert.match(phrase('later\u202etype', 'from'), /later\[U\+202e\]type/)
  assert.equal(reading('new'), '“new”')
})
test('sizes', () => {
  assert.deepEqual([0, 999, 1000, 15_500_000, 2e15].map(size), ['0 bytes', '999 bytes', '1.0 KB', '16 MB', '2000 TB'])
})
test('the way back between views undoes what a link changed, and nothing else', () => {
  let t: Trip = { view: 'overview', slots: slots(), steps: [] }
  t = visit(t, 'files')
  t.slots.files = { q: { ...initial, text: 'mine', offset: 50 }, trail: [place('file', 'a', 'a')], top: 320 }
  const mine = t.slots.files
  t = visit(t, 'collections')
  t = visit(t, 'files', { only: { label: 'members', query: { collection: 'x' } } })
  assert.equal(t.slots.files.q.text, '')
  assert.equal(t.slots.files.trail.length, 0)
  t.slots.collections = { ...t.slots.collections, q: { ...initialCollections, text: 'later' } }
  t = leave(t)
  assert.equal(t.view, 'collections')
  assert.deepEqual(t.slots.files, { ...mine, keep: true })
  assert.equal(t.slots.collections.q.text, 'later')
  t = leave(leave(t))
  assert.equal(t.view, 'overview')
  assert.equal(leave(t), t)
  assert.equal(visit(t, 'overview'), t)
  for (let i = 0; i < 200; i++) t = visit(t, i % 2 ? 'files' : 'versions')
  assert.equal(t.steps.length, 50)
})
test('collections that other views show are left out at first, and can be asked for', () => {
  const [first, w] = collectionQuery(initialCollections)
  assert.ok(!(first.kinds as string[]).includes('equal-files') && !(first.kinds as string[]).includes('versions') && first.kinds!.length > 5)
  assert.deepEqual(w, { offset: 0, limit: 50 })
  assert.deepEqual(collectionQuery({ ...initialCollections, kind: '' })[0].kinds, [])
  assert.equal(initialCollections.kind, own)
})
test('the end of a path of either system', () => {
  assert.deepEqual(['/a/b.txt', 'C:\\x\\y.pdf', '\\\\server\\share', ''].map(short), ['b.txt', 'y.pdf', 'share', ''])
})
test('larger and smaller text', () => {
  assert.equal(zoom(1, '='), 1.1)
  assert.equal(zoom(3, '+'), 3)
  assert.equal(zoom(0.8, '-'), 0.8)
  assert.equal(zoom(2, '-'), 1.75)
  assert.equal(zoom(2, '0'), 1)
  assert.equal(zoom(2, 'a'), undefined)
})

test('a restriction is never claimed when it is off, broken or incomplete', () => {
  const workers = [
    { name: 'picture', contained: true },
    { name: 'page', contained: false, why: 'no renderer' },
  ]
  const off = restricted({ requested: false, ready: false, workers, failed: 0, left: 0 })
  assert.match(off.text, /with your permissions, not contained/)
  assert.equal(off.warn, false)
  const broken = restricted({ requested: true, ready: false, why: 'no kernel support', workers, failed: 0, left: 0 })
  assert.match(broken.text, /previews are off: no kernel support/)
  assert.equal(broken.warn, true)
  const on = restricted({ requested: true, ready: true, workers, failed: 0, left: 0 })
  assert.match(on.text, /restricted processes\. Not available: page \(no renderer\)/)
})

test('a path is told from the folder that was analysed', () => {
  const roots = ['C:\\me\\Demo']
  assert.deepEqual(where('C:\\me\\Demo\\a\\b.txt', roots), { folder: 'a\\', name: 'b.txt' })
  assert.deepEqual(where('C:\\me\\Demo\\b.txt', roots), { folder: '', name: 'b.txt' })
  assert.equal(inside('C:\\me\\Demo2\\b.txt', roots), 'C:\\me\\Demo2\\b.txt') // another folder with a longer name
  assert.equal(inside('/x/one/b', ['/x/one/', '/x/two']), 'one/b')
  assert.equal(inside('/x/two/c/b', ['/x/one', '/x/two']), 'two/c/b')
  assert.deepEqual(where('b.txt'), { folder: '', name: 'b.txt' })
  assert.equal(inside('/a/b', []), '/a/b')
})
test('formats get short words, and unknown ones are not hidden', () => {
  assert.equal(format('application/pdf'), 'PDF')
  assert.equal(format('image/jpeg'), 'JPEG image')
  assert.equal(format('audio/x-wav'), 'WAV audio')
  assert.equal(format(), 'Unknown')
  assert.equal(format('application/x-later\u202e'), 'application/x-later[U+202e]')
  for (const x of [cares, findings]) assert.ok(Object.keys(x).length > 2)
})
test('lists begin in the order that a person chose last, and never with a hidden filter', () => {
  const look = { appearance: 'dark', zoom: 1, inspector: 46, views: { files: { sort: 'size', descending: true }, collections: { everything: true } } }
  const s = starting(look)
  assert.deepEqual([s.files.sort, s.files.descending, s.files.text, s.files.filter, s.files.only], ['size', true, '', 'All files', undefined])
  assert.deepEqual([s.collections.sort, s.collections.descending, s.collections.kind], ['strength', true, ''])
  assert.equal(starting().collections.kind, own)
  const at = slots(s)
  at.files.q = { ...at.files.q, text: 'mine', offset: 100 }
  const usual = reordered(at, starting())
  assert.deepEqual([usual.files.q.sort, usual.files.q.descending, usual.files.q.text, usual.files.q.offset], ['path', false, 'mine', 0])
})
