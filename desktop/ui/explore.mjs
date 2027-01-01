// The production page with the real bridge and engine behind it, in Chromium.
//   npm run build && npm run explore
// It makes two reviews about files that don't exist. Calls go through a pipe to
// fixture -answer, and nothing else can be reached.
import { chromium } from 'playwright'
import { execFileSync, spawn } from 'node:child_process'
import { mkdtempSync, rmSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join } from 'node:path'
import { createInterface } from 'node:readline'
import assert from 'node:assert/strict'

const dir = mkdtempSync(join(tmpdir(), 'review-explore-'))
const program = join(dir, process.platform === 'win32' ? 'fixture.exe' : 'fixture')
execFileSync('go', ['build', '-o', program, './fixture'], { stdio: 'inherit' })
const make = (name, files, equal, hub) =>
  JSON.parse(execFileSync(program, ['-files', files, '-equal', equal, '-hub', hub, '-out', join(dir, name)])).made
const made = make('large', 6000, 2000, 1500)
const small = make('small', 300, 3, 3)

const go = spawn(program, ['-answer', join(dir, 'large'), join(dir, 'small')], { stdio: ['pipe', 'pipe', 'inherit'] })
const waiting = []
createInterface({ input: go.stdout }).on('line', (line) => waiting.shift()(line))
const calls = []
let slow = () => 0
async function answer(name, args) {
  const line = await new Promise((done) => {
    waiting.push(done)
    go.stdin.write(JSON.stringify({ Name: name, Args: args }) + '\n')
  })
  calls.push({ name, args, bytes: line.length })
  await new Promise((done) => setTimeout(done, slow(name, args)))
  return line
}

const browser = await chromium.launch({ executablePath: process.env.CHROME })
try {
  const page = await browser.newPage({ viewport: { width: 1280, height: 800 } })
  page.setDefaultTimeout(4000)
  const wrong = []
  page.on('pageerror', (e) => wrong.push(e.message))
  await page.exposeFunction('ask', answer)
  const assets = { '/': 'ui/index.html', '/style.css': 'ui/style.css', '/app.js': 'out/app.js' }
  await page.route('**/*', (r) => {
    const u = new URL(r.request().url())
    if (u.origin === 'https://review.invalid') {
      if (u.pathname === '/wails/runtime.js')
        return r.fulfill({
          contentType: 'text/javascript',
          body: `export const Call = { async ByName(name, ...args) {
            const reply = JSON.parse(await window.ask(name.split('.').at(-1), args))
            if (reply.error) throw Error(reply.error)
            return reply.value
          } }`,
        })
      if (Object.hasOwn(assets, u.pathname)) return r.fulfill({ path: assets[u.pathname] })
    }
    wrong.push(u.href)
    return r.abort()
  })
  await page.goto('https://review.invalid')
  const text = (s) => page.getByText(s, { exact: false }).first().waitFor()
  const focused = () => page.evaluate(() => document.activeElement.textContent)
  const button = (name) => page.getByRole('button', { name })
  const aside = page.locator('.view:not([hidden]) aside')
  const rows = page.locator('.view:not([hidden]) tbody tr')
  const search = page.getByRole('searchbox')
  const find = async (id) => {
    await search.fill('f' + String(Number(BigInt('0x' + id) & 0xffffffffn)).padStart(7, '0'))
    await page.waitForFunction(() => {
      const table = document.querySelector('.view:not([hidden]) table')
      return table.getAttribute('aria-busy') === 'false' && table.querySelectorAll('tbody tr').length === 1
    })
    await rows.first().getByRole('button').press('Enter')
    await aside.getByText('Evidence loaded').waitFor()
  }

  // ---- a large list without a hundred presses of Next
  await button('Open review folder').press('Enter')
  await text('1–50 of 6000')
  const next = button('Next')
  await next.focus()
  for (const range of ['51–100', '101–150', '151–200']) {
    await page.keyboard.press('Enter')
    await text(range + ' of 6000')
    assert.equal(await focused(), 'Next')
  }
  const jump = page.getByLabel('Go to')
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
  await aside.getByText('Offered beside other names, because the relation is uncertain.').waitFor()
  await aside.getByText('not verified').waitFor()
  const offer = aside.locator('.offer').first()
  const source = await offer.locator('.to').first().innerText()
  await offer.locator('.to').first().press('Enter')
  await page.waitForFunction((t) => document.activeElement.tagName === 'H2' && document.activeElement.textContent === t, source)
  await aside.getByText('Evidence loaded').waitFor()
  await page.keyboard.press('Escape')
  await page.waitForFunction((t) => document.activeElement.textContent === t, source)
  assert.equal(await aside.locator('h2').innerText(), own)
  await offer.getByRole('button', { name: 'a copy that was cut off' }).click()
  await aside.getByRole('heading', { name: 'Probable copies' }).waitFor()
  const link = await aside.innerText()
  for (const s of ['Found: proven', 'Suggests a copy that was cut off: possible', 'the file you came from', 'What this does not show', 'does not say that it was cut from it', 'Compared by the program', own, source])
    assert.ok(link.includes(s), s)
  // From the relation to the other file, and its own relations.
  await aside.locator('.links .to').nth(1).click()
  await aside.getByText('This file begins with').waitFor()
  await aside.getByRole('button', { name: /^Back to/ }).click()
  await aside.getByRole('button', { name: /^Back to/ }).click()
  assert.equal(await aside.locator('h2').innerText(), own)

  // ---- a file with very many relations
  const before = calls.length
  await find(made.Hub)
  await aside.getByRole('heading', { name: 'Similar · 1499' }).waitFor()
  assert.equal(await aside.locator('.links li').count(), 10)
  await aside.getByLabel('Go to').fill('1234')
  await aside.getByLabel('Go to').press('Enter')
  const line = aside.locator('.links li').nth(3)
  await page.waitForFunction(() => document.querySelector('.view:not([hidden]) aside section')?.getAttribute('aria-busy') === 'false')
  assert.deepEqual(calls.at(-1).args.at(-1), { offset: 1230, limit: 10 })
  const other = await line.locator('.to').innerText()
  await line.getByRole('button', { name: 'Evidence' }).click()
  await aside.getByText('97 % of one and 91 % of the other').waitFor()
  await page.keyboard.press('Escape')
  await page.waitForFunction((t) => document.activeElement.closest('li')?.querySelector('.to').textContent === t, other)
  assert.ok(Math.max(...calls.slice(before).map((c) => c.bytes)) < 60_000)

  // ---- groups of equal files
  await button('Exact duplicates').click()
  await text('1–50 of')
  await rows.first().getByRole('button').click()
  await aside.getByText('2000 files have the same bytes').waitFor()
  assert.equal(await aside.locator('.links li').count(), 25)
  const group = await aside.innerText()
  for (const s of ['arithmetic, not space that is safe to free', 'A file system may still free less', '1 of 2000 files']) assert.ok(group.includes(s), s)
  await aside.getByLabel('Go to').fill('1990')
  await aside.getByRole('button', { name: 'Go', exact: true }).click()
  await page.waitForFunction(() => document.querySelector('.view:not([hidden]) aside .links')?.getAttribute('aria-busy') === 'false')
  assert.deepEqual(calls.at(-1).args.at(-1), { offset: 1975, limit: 25 })
  const member = await aside.locator('.links .to').nth(5).innerText()
  await aside.locator('.links .to').nth(5).click()
  await aside.getByText('Evidence loaded').waitFor()
  assert.equal(await aside.locator('h2').innerText(), member)
  await aside.getByRole('button', { name: 'Show all 2000 equal files' }).click()
  await aside.getByText('2000 files have the same bytes').waitFor()
  await page.keyboard.press('Escape')
  await page.keyboard.press('Escape')
  await page.waitForFunction((t) => document.activeElement.textContent === t, member)
  // A group whose storage nobody looked at.
  const five = rows.filter({ has: page.locator('td:nth-child(2)', { hasText: /^5$/ }) })
  await five.first().getByRole('button').click()
  await aside.getByText('Unknown. The scan did not record').waitFor()
  assert.doesNotMatch((await page.locator('main').innerText()).toLowerCase(), /safe to delete|can be deleted|unnecessary|delete/)

  // ---- the other view is as it was left
  await button('Files').click()
  assert.equal(await aside.getByRole('heading', { name: 'Similar · 1499' }).count(), 1)
  assert.match(await search.inputValue(), /^f0/)

  // ---- rapid choices: the last one counts
  await search.fill('')
  await text('1–50 of 6000')
  slow = (name) => (name === 'Inspect' ? 30 + Math.random() * 120 : 0)
  for (let i = 0; i < 12; i++) await rows.nth(i).getByRole('button').click()
  const last = await rows.nth(11).getByRole('button').innerText()
  await aside.getByText('Evidence loaded').waitFor()
  await page.waitForTimeout(250)
  assert.equal(await aside.locator('h2').innerText(), last)
  assert.equal(await aside.getByText('Evidence loaded').count(), 1)

  // ---- another review while answers about this one are on their way
  slow = (name, args) => (args[0] === 1 && name !== 'Close' ? 500 : 0)
  await rows.nth(3).getByRole('button').click()
  await button('Exact duplicates').click()
  await button('Close review').click()
  await button('Open review folder').click()
  await text('1–50 of 300')
  await page.waitForTimeout(700)
  await text('1–50 of 300')
  assert.equal(await page.locator('aside').count(), 0)
  await button('Exact duplicates').click()
  await text(small.Copies + ' groups')

  assert.equal(await page.locator('iframe,img,script:not([src]),a').count(), 0)
  assert.deepEqual(wrong, [])
  const worst = {}
  for (const c of calls) worst[c.name] = Math.max(worst[c.name] ?? 0, c.bytes)
  console.log('largest answer in bytes', worst)
} finally {
  await browser.close()
  go.kill()
  rmSync(dir, { recursive: true })
}
