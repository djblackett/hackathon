// The overview, versions, collections and the way between all views, in the page
// with the real bridge.
//   npm run build && npm run explore
import assert from 'node:assert/strict'
import { run } from './harness.mjs'

await run([{ files: 3000, family: 400 }, { files: 300 }], async (t) => {
  const { page, view, aside, rows, search, button, nav, text, focused, total, calls } = t
  const [made, small] = t.made
  const title = () => view.locator('.title').innerText()
  const heading = (name) => aside.getByRole('heading', { name }).first().waitFor()

  // ---- every number of the overview leads to as many results, and back to itself
  await button('Open review folder').press('Enter')
  await text('What was read')
  await t.accessible('overview')
  const numbers = view.locator('.cards li button')
  const n = await numbers.count()
  assert.ok(n > 25, String(n))
  for (let i = 0; i < n; i++) {
    const said = await numbers.nth(i).innerText()
    await numbers.nth(i).press('Enter')
    assert.equal(await total(), Number(said.split(' ')[0].replace(/,/g, '')), said)
    assert.equal(await focused(), await title())
    await page.keyboard.press('Alt+ArrowLeft')
    await page.waitForFunction((s) => document.activeElement.innerText === s, said)
  }
  assert.equal(await button('Back to').count(), 0)

  // ---- a family with a complete order
  await nav('Versions').click()
  await t.settled()
  assert.equal(await focused(), 'Versions')
  await t.accessible('versions')
  const byFiles = view.getByRole('button', { name: 'Documents' })
  await byFiles.click()
  await byFiles.click()
  await view.locator('th[aria-sort=descending]').waitFor()
  await t.settled()
  assert.equal(await rows.first().locator('td').nth(2).innerText(), '400')
  await rows.nth(1).getByRole('button').press('Enter')
  await heading('Documents · 60')
  const ordered = await aside.innerText()
  for (const s of ['The documents state a complete order', 'Place 1 of 60 as stated', 'dates of the files, their names and their length', 'They can be wrong or forged', 'What this does not show', 'possible'])
    assert.ok(ordered.includes(s), s)
  const places = async () => (await aside.locator('ol .sure').allInnerTexts()).map((s) => /Place (\d+) of/.exec(s)?.[1]).filter(Boolean)
  assert.deepEqual(await places(), Array.from({ length: 25 }, (_, i) => String(i + 1)))
  await aside.getByRole('button', { name: 'Next' }).first().click()
  await aside.getByText('Place 26 of 60').waitFor()
  assert.equal(await aside.locator('ol').getAttribute('start'), '26')
  await t.accessible('family')

  // To a member, its relations, and back to the same member.
  const member = await aside.locator('ol .to').nth(3).innerText()
  await aside.locator('ol .to').nth(3).press('Enter')
  await aside.getByText('Evidence loaded').waitFor()
  assert.equal(await aside.locator('h2').innerText(), member)
  await aside.getByRole('button', { name: 'Family of versions', exact: true }).first().click()
  await heading('Documents · 60')
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await aside.getByText('Place 26 of 60').waitFor()
  await page.waitForFunction((s) => document.activeElement.textContent === s, member)

  // To the members under Files, and back to the family as it was left.
  await aside.getByRole('button', { name: 'List them under Files' }).press('Enter')
  assert.equal(await total(), 60)
  await text('Only members of this family')
  await search.fill('f000049')
  assert.ok((await total()) < 60)
  await t.accessible('files with a limit')
  await button('Show all files and not only').click()
  assert.equal(await focused(), '')
  await search.fill('')
  assert.equal(await total(), 3000)
  await button('Back to Versions').click()
  await aside.getByText('Place 26 of 60').waitFor()
  assert.equal(await focused(), 'List them under Files')
  assert.equal(await rows.first().locator('td').nth(2).innerText(), '400')

  // ---- a large family without an order
  await rows.first().getByRole('button').click()
  await heading('Documents · 400')
  await aside.getByText('The list below is in no order').waitFor()
  assert.equal(await aside.locator('ol').count(), 0)
  assert.equal(await aside.getByText(/Place \d/).count(), 0)
  await aside.getByLabel('Go to').first().fill('390')
  await aside.getByLabel('Go to').first().press('Enter')
  await aside.getByText('376–400 of 400').waitFor()
  await view.getByRole('combobox', { name: 'Order' }).selectOption('Contradictory statements')
  await t.settled()
  await rows.first().getByRole('button').click()
  await heading('Contradictions')

  // ---- collections
  await nav('Collections').click()
  await t.settled()
  await t.accessible('collections')
  const reasons = (await view.locator('tbody td:nth-child(2)').allInnerTexts()).filter((s) => s === 'Versions' || s === 'The same bytes')
  assert.deepEqual(reasons, [])
  await view.getByRole('combobox', { name: 'Reason' }).selectOption('versions')
  await t.settled()
  const files = view.getByRole('button', { name: 'Files', exact: true })
  await files.click()
  await files.click()
  await view.locator('th[aria-sort=descending]').waitFor()
  await t.settled()
  await rows.first().getByRole('button').click()
  await aside.getByText('Nobody has confirmed it').waitFor()
  await aside.getByText('It does not say where the files should be stored').waitFor()
  await heading('Members · 400')
  await t.accessible('collection')
  await aside.getByRole('button', { name: 'Order of these versions' }).press('Enter')
  await heading('Documents · 400')
  await aside.getByRole('button', { name: 'The collection that rests on it' }).click()
  await heading('Members · 400')
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await heading('Members · 400')
  assert.equal(await focused(), 'Order of these versions')
  await aside.getByRole('button', { name: 'List them under Files' }).click()
  assert.equal(await total(), 400)
  await page.keyboard.press('Alt+ArrowLeft')
  await heading('Members · 400')

  // A file in several collections says so, and names them.
  await nav('Files').click()
  await view.getByRole('combobox', { name: 'Filter' }).selectOption('In several collections')
  await t.settled()
  await rows.first().getByRole('button').click()
  await aside.getByText('That does not say which one matters').waitFor()
  assert.ok((await aside.locator('[data-key^="collection "]').count()) > 1)
  await aside.locator('[data-key^="collection "]').first().click()
  await aside.getByText('Collection loaded').waitFor()
  await view.getByRole('combobox', { name: 'Filter' }).selectOption('Fits several, joined none')
  await t.settled()
  await rows.first().getByRole('button').click()
  await heading(/^Fits \d+ files and joined none/)
  await t.accessible('file')

  // ---- scrolling, search and choice survive a visit elsewhere
  await view.getByRole('combobox', { name: 'Filter' }).selectOption('All files')
  await t.settled()
  await rows.nth(30).getByRole('button').click()
  await aside.getByText('Evidence loaded').waitFor()
  await view.locator('.scroll').evaluate((e) => (e.scrollTop = 700))
  const left = await rows.nth(30).innerText()
  await nav('Overview').click()
  await view.getByRole('button', { name: /without a proposal/ }).click()
  await t.settled()
  await button('Back to Overview').click()
  await nav('Files').click()
  await t.settled()
  assert.equal(await view.locator('tr.selected').innerText(), left)
  assert.equal(await view.locator('.scroll').evaluate((e) => e.scrollTop), 700)
  await aside.getByText('Evidence loaded').waitFor()

  // ---- answers that come late
  await nav('Versions').click()
  await view.getByRole('combobox', { name: 'Order' }).selectOption('All families')
  await t.settled()
  t.slow = (name) => (name === 'Family' ? 30 + Math.random() * 150 : 0)
  for (let i = 2; i < 12; i++) await rows.nth(i).getByRole('button').click()
  await page.waitForTimeout(300)
  const at = await rows.nth(11).locator('td').nth(1).innerText()
  await aside.getByText('Family loaded').waitFor()
  assert.equal(await aside.locator('[data-key=first]').innerText(), at)
  const slowly = { a: 400, ab: 200 }
  t.slow = (name, args) => (name === 'Families' ? (slowly[args[1].text] ?? 0) : 0)
  for (const s of ['a', 'ab', 'number-46']) {
    await search.fill(s)
    await page.waitForTimeout(120)
  }
  const few = await total()
  await page.waitForTimeout(450)
  assert.equal(await total(), few)
  assert.ok(few > 0 && few < made.Families)

  // ---- a narrow window, as with a zoom of 200 %
  t.slow = () => 0
  await page.setViewportSize({ width: 640, height: 400 })
  for (const v of ['Overview', 'Files', 'Exact duplicates', 'Versions', 'Collections']) {
    await nav(v).click()
    await page.waitForTimeout(100)
    assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= innerWidth), v + ' is wider than the window')
    await t.accessible(v + ' narrow')
  }
  await page.setViewportSize({ width: 1280, height: 800 })

  // ---- colours of a contrast theme: what is chosen still stands out
  await page.emulateMedia({ forcedColors: 'active' })
  await rows.nth(2).getByRole('button').click()
  const marked = (s) => page.evaluate((s) => [...document.querySelectorAll(s)].filter((e) => e.checkVisibility() && (getComputedStyle(e).outlineStyle === 'solid' || getComputedStyle(e).borderBottomWidth === '6px')).length, s)
  assert.equal(await marked('.view:not([hidden]) tbody tr'), 1)
  assert.equal(await marked('nav button'), 1)
  await page.emulateMedia({ forcedColors: 'none' })

  // ---- the keys for larger text, up to 200 %, with a file open beside the table
  await nav('Files').click()
  await t.settled()
  await rows.nth(1).getByRole('button').click()
  await aside.getByText('Evidence loaded').waitFor()
  for (let i = 0; i < 5; i++) await page.keyboard.press('Control+=')
  assert.equal(await page.evaluate(() => getComputedStyle(document.documentElement).zoom), '2')
  const box = await page.evaluate(() => {
    const at = (s) => document.querySelector('.view:not([hidden]) ' + s).getBoundingClientRect().toJSON()
    return { wide: document.documentElement.scrollWidth <= innerWidth, high: document.documentElement.scrollHeight <= innerHeight, table: at('.scroll'), aside: at('aside') }
  })
  assert.ok(box.wide && box.high && box.table.height > 60 && box.aside.height > 60 && box.aside.y >= box.table.y + box.table.height - 1 && box.aside.y + box.aside.height <= 801, JSON.stringify(box))
  await t.accessible('200 %')
  await page.keyboard.press('Control+0')
  assert.equal(await page.evaluate(() => getComputedStyle(document.documentElement).zoom), '1')

  // ---- another review while answers about this one are on their way
  t.slow = (name, args) => (args[0] === 1 && name !== 'Close' ? 400 : 0)
  await nav('Versions').click()
  await search.fill('')
  await nav('Overview').click()
  await button('Close review').click()
  await button('Open review folder').click()
  await text('300 files.')
  await page.waitForTimeout(600)
  await text('300 files.')
  assert.equal(await button('Back to').count(), 0)
  await nav('Versions').click()
  assert.equal(await total(), small.Families)
  const old = calls.length
  await nav('Collections').click()
  await t.settled()
  assert.deepEqual([...new Set(calls.slice(old).map((c) => c.args[0] > 1))], [true])
  assert.doesNotMatch((await page.locator('main').innerText()).toLowerCase(), /safe to delete|can be deleted|unnecessary/)
})
