import test from 'node:test'
import assert from 'node:assert/strict'
import { Latest, initial, query, safe } from './state.ts'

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
