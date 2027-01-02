// The whole way through the window with real analyses of made-up files: first
// start, choosing, checking, starting, watching, stopping, a program that is
// killed, going on, closing, results and earlier analyses.
//   npm run build && node ui/flow.mjs
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { createHash } from 'node:crypto'
import { existsSync, lstatSync, readdirSync, readFileSync } from 'node:fs'
import { join } from 'node:path'
import { run } from './harness.mjs'

const sets = 12
// Names, sizes, times and checksums of everything in a folder.
function state(dir) {
  const h = createHash('sha256')
  for (const e of readdirSync(dir, { recursive: true }).sort()) {
    const s = lstatSync(join(dir, e))
    h.update(`${e} ${s.size} ${s.mtimeMs} ${s.mode}\n`)
    if (s.isFile()) h.update(readFileSync(join(dir, e)))
  }
  return h.digest('hex')
}

let before, made
await run(
  [],
  async (t) => {
    const { page, button, accessible, calls, dir } = t
    const title = (s) => page.getByRole('heading', { level: 2, name: s }).waitFor()
    const focus = (s) => page.waitForFunction((s) => document.activeElement?.textContent.includes(s), s)
    const narrow = async (where) => {
      for (const [width, height, zoom] of [[650, 450, 1], [1000, 700, 2], [400, 600, 1]]) {
        await page.setViewportSize({ width, height })
        await page.evaluate((z) => {
          document.documentElement.style.setProperty('zoom', z)
          document.documentElement.style.setProperty('--zoom', z)
        }, String(zoom))
        const wide = await page.evaluate(() => [...document.querySelectorAll('main:not([hidden] *), header')].filter((e) => e.scrollWidth > e.clientWidth + 1).map((e) => e.className || e.tagName))
        assert.deepEqual(wide, [], `${where} at ${width} and ${zoom}`)
      }
      await page.evaluate(() => {
        document.documentElement.style.removeProperty('zoom')
        document.documentElement.style.removeProperty('--zoom')
      })
      await page.setViewportSize({ width: 1280, height: 800 })
    }

    // First start: three ways on, no table, no account, nothing written.
    await title('What would you like to do?')
    await button('Open review folder').waitFor()
    await page.getByText('None yet.').waitFor()
    assert.equal(await page.locator('table').count(), 0)
    assert.equal(existsSync(join(dir, 'app')), false)
    await accessible('the first start')
    await narrow('the first start')

    // A cancelled dialog changes nothing, and a folder leads on.
    await button('Choose a folder to analyse').press('Enter')
    await page.waitForFunction(() => !document.querySelector('.ways button').disabled)
    await title('What would you like to do?')
    await button('Choose a folder to analyse').press('Enter')
    await title('New analysis')
    await focus('New analysis')
    await page.getByRole('checkbox', { name: 'Compare pictures' }).and(page.locator(':enabled')).waitFor()
    assert.equal(await page.getByRole('checkbox', { name: 'Compare pictures' }).isChecked(), true)
    for (const x of ['Recognise text', 'Label what', 'Describe pictures', 'Look for readable parts']) assert.equal(await page.getByRole('checkbox', { name: x }).isChecked(), false, x)
    await page.getByText('Needs model files that are not installed').first().waitFor()
    await page.getByText('Advanced settings').click()
    await accessible('the settings')
    await narrow('the settings')

    // A folder that is gone blocks the way until it is removed.
    await button('Add another folder').press('Enter')
    await page.getByText('Can’t be analysed').waitFor()
    assert.equal(await button('Check before starting').isDisabled(), true)
    await button(/^Remove .*missing/).press('Enter')
    await page.waitForFunction(() => !document.querySelector('.screen .primary').disabled)

    // Results among the files are refused.
    await button('Choose another place').press('Enter')
    await page.getByText('would be kept among the files').waitFor()
    assert.equal(await button('Check before starting').isDisabled(), true)
    await button('Use the usual place').press('Enter')
    await page.getByText('(the usual place)').waitFor()

    // The check counts, says what stays as it is, and can be left again.
    await button('Check before starting').click()
    await title('Check before starting')
    await page.getByText(`${made} files`).waitFor()
    await page.getByText('Your files stay as they are.').waitFor()
    await page.getByText('They are not restricted:').waitFor()
    await accessible('the check')
    await narrow('the check')
    await button('Change folders or settings').press('Enter')
    await title('New analysis')
    await page.getByRole('checkbox', { name: 'Look for readable parts' }).check()
    await button('Check before starting').click()
    await page.getByText('Look for readable parts of damaged files').waitFor()
    assert.equal(existsSync(join(dir, 'app')), false, 'nothing is written before the start')

    // It runs, tells each step once, and can be left alone.
    await button('Start analysis').click()
    await title('Analysis is running')
    await page.locator('progress').waitFor()
    await accessible('a running analysis')
    await button('Start page').press('Enter')
    await page.getByRole('region', { name: 'Running analysis' }).waitFor()
    assert.equal(await button('Choose a folder to analyse').isDisabled(), true)
    await button('Show progress').press('Enter')

    // Closing asks first. Keeping the window goes on, and Escape does the same.
    assert.equal(await t.ask('PressClose'), false)
    const box = page.getByRole('dialog', { name: 'The analysis is still running' })
    await box.waitFor()
    await focus('Keep the window open')
    await accessible('the question')
    await page.keyboard.press('Escape')
    await box.waitFor({ state: 'hidden' })

    // Stopping is done only when everything is written.
    await button('Stop analysis').press('Enter')
    await title('Analysis stopped before its end')
    await focus('Analysis stopped before its end')
    await page.getByText('The finished part is kept.').waitFor()
    const places = () => readdirSync(join(dir, 'app', 'Analyses'))
    assert.equal(places().length, 1)
    const folder = join(dir, 'app', 'Analyses', places()[0])
    assert.equal(JSON.parse(readFileSync(join(folder, 'job.json'))).status.state, 'cancelled')
    assert.equal(existsSync(join(folder, 'names.json')), false, 'a stopped analysis has no results')
    await accessible('a stopped analysis')
    await button('Look at the finished part').press('Enter')
    await page.getByText('This analysis did not finish.').waitFor()
    await page.getByText('not reached before the scan ended').or(page.getByText('files analysed')).first().waitFor()
    await accessible('a part')

    // It goes on, and the program is killed in the middle.
    await button('Start page').press('Enter')
    await page.getByRole('heading', { name: 'Resume an interrupted analysis' }).waitFor()
    await page.getByText(/^Stopped before its end/).waitFor()
    await accessible('the start with an unfinished analysis')
    await button(/^Go on…: /).press('Enter')
    await title('Go on with an analysis')
    await page.getByText('It goes on with the same folders and settings, in the same place.').waitFor()
    await accessible('going on')
    await narrow('going on')
    await button('Go on').and(page.locator('.primary')).click()
    await title('Analysis is running')
    await page.waitForTimeout(600)
    await t.kill()
    await t.again(['files'])
    await page.getByText('Interrupted: the program ended before the analysis did').waitFor()
    assert.equal(existsSync(join(folder, 'names.json')), false)

    // It goes on once more, to the end, and its results open by themselves.
    await button(/^Go on…: /).press('Enter')
    await button('Go on').and(page.locator('.primary')).click()
    await page.getByRole('heading', { level: 2, name: /^Analysis (complete|finished)/ }).waitFor({ timeout: 60_000 })
    await page.getByRole('heading', { name: /^What was found in / }).waitFor()
    await button('families of versions').waitFor()
    await accessible('the end')
    await narrow('the end')
    const found = async (name) => Number(/\d+/.exec(await button(name).innerText())[0])
    const copies = await found('groups of exact duplicates')
    const families = await found('families of versions')
    assert.ok(copies >= 2 * sets && families >= sets, `${copies} ${families}`)

    // Each number leads to a list of that length, and back.
    await button('groups of exact duplicates').press('Enter')
    assert.equal(await t.total(), copies)
    await button(/^Analysis (complete|finished)/).press('Enter')
    const damaged = await found('files with damage')
    await button('files with damage').press('Enter')
    assert.equal(await t.total(), damaged)
    await t.nav('Versions').click()
    assert.equal(await t.total(), families)
    await t.nav('Overview').click()
    await page.getByText('The analysis says that it is').waitFor()

    // Another start finds it, opens it, and forgets it without deleting it.
    await button('Close review').press('Enter')
    await title('What would you like to do?')
    await button(/^Open results: /).press('Enter')
    await page.getByText('The analysis says that it is').waitFor()
    await button('Start page').press('Enter')
    await button('Back to the results').press('Enter')
    await button('Start page').press('Enter')
    await button(/^Remove from list: /).press('Enter')
    await page.getByText('None yet. Analyses that you make').waitFor()
    assert.equal(existsSync(join(folder, 'names.json')), true, 'results stay')

    // A second analysis of the same folder gets its own place. The window is
    // closed while it runs, which saves what is finished.
    await button('Choose a folder to analyse').press('Enter')
    await button('Check before starting').click()
    await button('Start analysis').click()
    await title('Analysis is running')
    t.slow = (name) => (name === 'Progress' ? 700 : 0) // answers that come late
    assert.equal(await t.ask('PressClose'), false)
    await box.waitFor()
    await button('Stop, save and close').press('Enter')
    for (let i = 0; !(await t.ask('HasQuit')); i++) {
      assert.ok(i < 100, 'it did not close')
      await page.waitForTimeout(100)
    }
    assert.equal(places().length, 2)
    const second = places().find((p) => !folder.endsWith(p))
    assert.equal(JSON.parse(readFileSync(join(dir, 'app', 'Analyses', second, 'job.json'))).status.state, 'cancelled')

    // Bounded questions and answers, and the files as they were.
    for (const c of calls) assert.ok(c.bytes < 64_000, `${c.name} sent ${c.bytes} bytes`)
    assert.equal(state(join(dir, 'files')), before, 'the files changed')
    console.log('questions about progress', calls.filter((c) => c.name === 'Progress').length)
  },
  {
    choose: ['', 'files', 'missing', 'files/set-0000'],
    prepare: (dir, program) => {
      made = JSON.parse(execFileSync(program, ['-sources', join(dir, 'files'), '-files-only', '-collection', String(sets), '-out', join(dir, 'none')])).made.Files
      before = state(join(dir, 'files'))
    },
  },
)
console.log('the whole workflow works')
