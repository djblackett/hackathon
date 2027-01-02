// The production page with the real bridge and engine behind it, in Chromium,
// for explore.mjs and views.mjs. The reviews are about files that don't exist.
// Calls go through a pipe to fixture -answer, and nothing else can be reached.
import { chromium } from 'playwright'
import { execFileSync, spawn } from 'node:child_process'
import { mkdtempSync, readFileSync, rmSync } from 'node:fs'
import { createRequire } from 'node:module'
import { tmpdir } from 'node:os'
import { delimiter, join } from 'node:path'
import { createInterface } from 'node:readline'
import assert from 'node:assert/strict'

// run makes the reviews, opens the page and gives both to the test.
// choose lists the folders that the dialogs return, relative to those of the
// test; an empty one cancels. prepare can make them.
export async function run(reviews, test, { choose = [], demo, prepare } = {}) {
  const dir = mkdtempSync(join(tmpdir(), 'review-explore-'))
  let go, browser
  try {
    const program = join(dir, process.platform === 'win32' ? 'fixture.exe' : 'fixture')
    execFileSync('go', ['build', '-o', program, './fixture'], { stdio: 'inherit' })
    const made = reviews.map((o, i) =>
      JSON.parse(execFileSync(program, ['-out', join(dir, String(i)), ...Object.entries(o).flatMap(([k, v]) => ['-' + k, k === 'sources' ? join(dir, v) : v])])).made,
    )
    prepare?.(dir, program)
    const waiting = new Map()
    const begin = (...more) => {
      const dialogs = choose.map((d) => d && join(dir, d)).join(delimiter)
      go = spawn(program, ['-answer', '-library', join(dir, 'app'), ...(dialogs ? ['-choose', dialogs] : []), ...(demo ? ['-demo', join(dir, demo)] : []), ...more, ...reviews.map((_, i) => join(dir, String(i)))], { stdio: ['pipe', 'pipe', 'inherit'] })
      createInterface({ input: go.stdout }).on('line', (line) => {
        const { ID } = JSON.parse(line)
        waiting.get(ID)(line)
        waiting.delete(ID)
      })
    }
    begin()
    let asked = 0
    const calls = []
    const t = { dir, made, calls, slow: () => 0 }
    // The program ends at once, as if the system had killed it, and starts again.
    t.kill = async () => {
      const gone = new Promise((done) => go.once('exit', done))
      go.kill('SIGKILL')
      await gone
      waiting.clear()
    }
    t.again = async (next = []) => {
      choose = next
      begin()
      await page.reload()
    }
    const answer = async (name, args) => {
      const line = await new Promise((done) => {
        waiting.set(++asked, done)
        go.stdin.write(JSON.stringify({ ID: asked, Name: name, Args: args }) + '\n')
      })
      calls.push({ name, args, bytes: line.length })
      await new Promise((done) => setTimeout(done, t.slow(name, args)))
      return line
    }
    browser = await chromium.launch({ executablePath: process.env.CHROME })
    t.ask = async (name, ...args) => {
      const r = JSON.parse(await answer(name, args))
      if (r.error) throw Error(r.error)
      return r.value
    }
    const page = await browser.newPage({ viewport: { width: 1280, height: 800 } })
    page.setDefaultTimeout(4000)
    const wrong = []
    page.on('pageerror', (e) => wrong.push(e.message))
    page.on('console', (m) => m.type() === 'error' && wrong.push(m.text()))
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

    // What can be seen. Views that are hidden stay in the page.
    const view = page.locator('.view:not([hidden])')
    Object.assign(t, {
      page,
      view,
      aside: view.locator('aside'),
      rows: view.locator('tbody tr'),
      // The details of what was chosen are there.
      shown: () => view.locator('aside [role=status]', { hasText: /^Details of .* shown$/ }).waitFor({ state: 'attached' }),
      search: view.getByRole('searchbox'),
      button: (name) => page.getByRole('button', { name }),
      nav: (name) => page.getByRole('navigation').getByRole('button', { name, exact: true }),
      text: (s) => view.getByText(s).first().waitFor(),
      // The name of what has the focus, as far as it is given.
      named: () => page.evaluate(() => document.activeElement.getAttribute('aria-label') ?? document.activeElement.textContent),
      focused: () => page.evaluate(() => document.activeElement.textContent),
      settled: () => page.waitForFunction(() => document.querySelector('.view:not([hidden]) table')?.getAttribute('aria-busy') === 'false'),
      // The number of results above the table, once it is there.
      total: async () => {
        await t.settled()
        const s = await view.locator('.toolbar > [role=status]').innerText()
        return s.startsWith('No ') ? 0 : Number(/ of (\d+)/.exec(s)[1])
      },
      // Rules for WCAG 2.2 A and AA that a program can check. They find some
      // faults and prove nothing about what a person hears or sees.
      accessible: async (where) => {
        if (!(await page.evaluate(() => !!window.axe))) await page.evaluate(readFileSync(createRequire(import.meta.url).resolve('axe-core/axe.min.js'), 'utf8'))
        const found = await page.evaluate(async () => {
          const r = await window.axe.run(document, { runOnly: ['wcag2a', 'wcag2aa', 'wcag21a', 'wcag21aa', 'wcag22aa', 'best-practice'] })
          return r.violations.map((v) => [v.id, v.help, v.nodes.length, v.nodes[0].html.slice(0, 200)])
        })
        assert.deepEqual(found, [], where)
        if (process.env.SHOTS) await page.screenshot({ path: join(process.env.SHOTS, where.replaceAll(' ', '-') + '.png') })
      },
    })
    await test(t).catch(async (e) => {
      console.log('the page when it failed:', wrong, (await page.locator('body').innerText()).slice(0, 1500))
      throw e
    })
    assert.equal(await page.locator('iframe,img,script:not([src]),a').count(), 0)
    assert.deepEqual(wrong, [])
    const worst = {}
    for (const c of calls) worst[c.name] = Math.max(worst[c.name] ?? 0, c.bytes)
    console.log('largest answer in bytes', worst)
  } finally {
    await browser?.close()
    go?.kill()
    rmSync(dir, { recursive: true, maxRetries: 10, retryDelay: 100 })
  }
}
