// Files, relations and equal files, in the page with the real bridge.
//   npm run build && npm run explore
import assert from 'node:assert/strict'
import { run } from './harness.mjs'

await run([{ files: 6000, equal: 2000, hub: 1500 }, { files: 300, equal: 3, hub: 3 }], async (t) => {
  const { page, view, aside, rows, search, button, nav, text, focused, calls } = t
  const [made, small] = t.made
  const find = async (id) => {
    await search.fill('f' + String(Number(BigInt('0x' + id) & 0xffffffffn)).padStart(7, '0'))
    await page.waitForFunction(() => {
      const table = document.querySelector('.view:not([hidden]) table')
      return table.getAttribute('aria-busy') === 'false' && table.querySelectorAll('tbody tr').length === 1
    })
    await rows.first().getByRole('button').press('Enter')
    await t.shown()
  }

  // ---- a large list without a hundred presses of Next
  await button('Open existing results').press('Enter')
  await nav('Files').click()
  await text('1–50 of 6000')
  const next = button('Next')
  await next.focus()
  for (const range of ['51–100', '101–150', '151–200']) {
    await page.keyboard.press('Enter')
    await text(range + ' of 6000')
    assert.equal(await t.named(), 'Next')
  }
  const jump = view.getByLabel('Go to').first()
  await jump.fill('5177')
  await jump.press('Enter')
  await text('5151–5200 of 6000')
  await page.waitForFunction(() => document.activeElement.closest('tr')?.getAttribute('aria-rowindex') === '5178')
  await jump.fill('99999999')
  await jump.press('Enter')
  await text('5951–6000 of 6000')
  assert.equal(await next.getAttribute('aria-disabled'), 'true')

  // ---- a borrowed name leads to its source and to the relation, and back
  await find(made.Borrower)
  const own = await aside.locator('h2').innerText()
  await aside.getByRole('heading', { name: 'Names from related files' }).waitFor()
  await aside.getByText('An alternative only, because the relation is uncertain.').waitFor()
  await aside.getByText('not verified').waitFor()
  const offer = aside.locator('.offer').first()
  const source = await offer.locator('.to .name').first().innerText()
  await offer.locator('.to').first().press('Enter')
  await page.waitForFunction((t) => document.activeElement.tagName === 'H2' && document.activeElement.textContent === t, source)
  await t.shown()
  await page.keyboard.press('Escape')
  await page.waitForFunction((t) => document.activeElement.querySelector('.name')?.textContent === t, source)
  assert.equal(await aside.locator('h2').innerText(), own)
  await offer.getByRole('button', { name: 'a copy that was cut off' }).click()
  await aside.getByRole('heading', { name: 'Probable copies' }).waitFor()
  const link = (await aside.innerText()).replace(/\s+/g, ' ')
  await aside.getByText('Limitations').click()
  await aside.getByText('does not say that it was cut from it').waitFor()
  for (const s of ['the file you came from', 'Found: Proven', 'Suggests a copy that was cut off: Possible', 'Compared by the program', own, source])
    assert.ok(link.includes(s), s)
  // From the relation to the other file, and its own relations.
  await aside.locator('.links [data-key^=file]').nth(1).click()
  await aside.getByText('Begins with').waitFor()
  await aside.getByRole('button', { name: /^Back to/ }).click()
  await aside.getByRole('button', { name: /^Back to/ }).click()
  assert.equal(await aside.locator('h2').innerText(), own)

  // ---- a file with very many relations
  const before = calls.length
  await find(made.Hub)
  await aside.getByRole('heading', { name: /^Similar · 1,?499$/ }).waitFor()
  assert.equal(await aside.locator('.links li').count(), 10)
  const first = await aside.locator('.links li [data-key^=file]').first().innerText()
  await aside.getByLabel('Go to').fill('1234')
  await aside.getByLabel('Go to').press('Enter')
  const line = aside.locator('.links li').nth(3)
  // "Not busy" is also true before the page has asked. So wait for other rows.
  await page.waitForFunction((t) => document.querySelector('.view:not([hidden]) aside .links li [data-key^=file]')?.innerText !== t, first)
  await page.waitForFunction(() => !document.querySelector('.view:not([hidden]) aside section[aria-busy=true]'))
  assert.deepEqual(calls.at(-1).args.at(-1), { offset: 1230, limit: 10 })
  const other = await line.locator('[data-key^=file]').innerText()
  await line.getByRole('button', { name: 'Evidence' }).click()
  await aside.getByText('97 % of one and 91 % of the other').waitFor()
  await page.keyboard.press('Escape')
  await page.waitForFunction((t) => document.activeElement.closest('li')?.querySelector('[data-key^=file]').textContent === t, other)
  assert.ok(Math.max(...calls.slice(before).map((c) => c.bytes)) < 60_000)

  // ---- groups of equal files
  await nav('Exact duplicates').click()
  await text('1–50 of')
  await rows.first().getByRole('button').click()
  await aside.getByText('2,000 files with identical content').waitFor()
  assert.equal(await aside.locator('.links li').count(), 25)
  const group = await aside.innerText()
  for (const s of ['by arithmetic only', 'None of these numbers says what is safe to free', '1 of 2,000 named from their own evidence']) assert.ok(group.includes(s), s)
  await aside.getByLabel('Go to').fill('1990')
  await aside.getByRole('button', { name: 'Go', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.view:not([hidden]) aside .links')?.getAttribute('aria-busy') === 'false')
  assert.deepEqual(calls.at(-1).args.at(-1), { offset: 1975, limit: 25 })
  const member = await aside.locator('.links [data-key^=file] .name').nth(5).innerText()
  await aside.locator('.links [data-key^=file]').nth(5).click()
  await t.shown()
  assert.equal(await aside.locator('h2').innerText(), member)
  await aside.getByRole('button', { name: 'Show all 2,000 equal files' }).click()
  await aside.getByText('2,000 files with identical content').waitFor()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await page.waitForFunction((t) => document.activeElement.querySelector('.name')?.textContent === t, member)
  // A group whose storage nobody looked at.
  const five = rows.filter({ has: page.locator('td:nth-child(2)', { hasText: /^5$/ }) })
  await five.first().getByRole('button').click()
  await aside.getByText('Unknown. The scan did not record').waitFor()
  assert.doesNotMatch((await page.locator('main').innerText()).toLowerCase(), /safe to delete|can be deleted|unnecessary|delete/)

  // ---- the other view is as it was left
  await nav('Files').click()
  assert.equal(await aside.getByRole('heading', { name: /^Similar · 1,?499$/ }).count(), 1)
  assert.match(await search.inputValue(), /^f0/)

  // ---- rapid choices: the last one counts
  await search.fill('')
  await text('1–50 of 6000')
  t.slow = (name) => (name === 'Inspect' ? 30 + Math.random() * 120 : 0)
  for (let i = 0; i < 12; i++) await rows.nth(i).getByRole('button').click()
  const last = await rows.nth(11).locator('.name').innerText()
  await t.shown()
  await page.waitForTimeout(250)
  assert.equal(await aside.locator('h2').innerText(), last)
  assert.equal(await aside.locator('h2').count(), 1)

  // ---- another review while answers about this one are on their way
  t.slow = (name, args) => (args[0] === 1 && name !== 'Close' ? 500 : 0)
  await rows.nth(3).getByRole('button').click()
  await nav('Exact duplicates').click()
  await button('Close review').click()
  await button('Open existing results').click()
  await nav('Files').click()
  await text('1–50 of 300')
  await page.waitForTimeout(700)
  await text('1–50 of 300')
  assert.equal(await page.locator('aside').count(), 0)
  await nav('Exact duplicates').click()
  await text(small.Copies + ' groups')
})
