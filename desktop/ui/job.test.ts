import test from 'node:test'
import assert from 'node:assert/strict'
import { about, far, past, read, spares, standing, stage, time, words } from './job.ts'
import type { Ability, Progress, Recent } from './state.ts'

const p = (x: Partial<Progress>) => ({ Stage: '', Done: 0, Total: 0, Saving: false, ...x }) as Progress

test('only what the engine knows is told', () => {
  assert.equal(far(p({ Stage: 'list' as Progress['Stage'] })), 'Looking for files')
  assert.equal(far(p({ Stage: 'list' as Progress['Stage'], Done: 1 })), '1 file found so far')
  assert.equal(far(p({ Stage: 'open' as Progress['Stage'], Done: 3, Total: 1200 })), '3 of 1,200')
  assert.equal(far(p({ Stage: 'looks' as Progress['Stage'], Done: 3, Total: 9 })), '3 of 9 found so far')
  assert.equal(far(p({ Stage: 'open' as Progress['Stage'] })), '')
  assert.equal(stage('something later'), 'Comparing files')
  assert.equal(time(59), '59 s')
  assert.equal(time(61), '1 min 1 s')
  assert.equal(time(7260), '2 h 1 min')
  assert.equal(about(20), 'less than a minute')
  assert.equal(about(61), 'about 1 minute')
  assert.equal(about(3 * 3600), 'about 3 hours')
  assert.deepEqual(read({ found: 5, opened: 2, leftOut: 1, failed: 2 }), ['5 files found', '2 read', '1 left alone: links, special files, or only in a cloud', '2 with errors while they were read'])
})
test('partial work is never called complete', () => {
  for (const State of ['pending', 'running', 'cancelling', 'cancelled', 'interrupted', 'failed', 'later'] as Progress['State'][]) {
    assert.doesNotMatch(standing(p({ State })), /complete|finished/i)
    assert.doesNotMatch(past({ state: State } as Recent), /^complete|^finished/i)
  }
  assert.match(standing(p({ State: 'cancelling' as Progress['State'] })), /^Stopping/)
  assert.match(standing(p({ State: 'completed-with-warnings' as Progress['State'] })), /gaps/)
})
test('going on promises only what was measured', () => {
  const on = (id: string) => ({ id, on: true, standing: 'ready' }) as Ability
  assert.match(spares([on('names'), on('pictures')]), /as long as a new analysis/)
  assert.match(spares([on('ocr')]), /Matching saved results/)
})
test('unknown errors stay hidden, as they can hold paths', () => {
  assert.equal(words(Error('An analysis is running.')), 'An analysis is running.')
  for (const e of ['open /home/me/x: denied.', 'C:\\x is gone.', 'panic', Error('lower case.')]) assert.match(words(e), /^This did not work/)
})
