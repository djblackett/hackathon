import test from 'node:test'
import assert from 'node:assert/strict'
import { back, go, Latest, initial, pageOf, phrase, place, query, reading, safe, size } from './state.ts'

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
