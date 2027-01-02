// Previews of real files, good and hostile ones, with the real bridge, engine and
// workers.
//   npm run build && node ui/previews.mjs
import assert from 'node:assert/strict'
import { execFileSync } from 'node:child_process'
import { appendFileSync, rmSync } from 'node:fs'
import { join } from 'node:path'
import { run } from './harness.mjs'

await run([{ sources: 'sources' }, { files: 300 }], async (t) => {
  const { page, view, aside, rows, search, button, nav, calls } = t
  const snapshot = (flag) => execFileSync(join(t.dir, process.platform === 'win32' ? 'fixture.exe' : 'fixture'), [flag, join(t.dir, 'before.json'), join(t.dir, 'sources')]).toString()
  const status = aside.locator('.preview [role=status]')
  const find = async (name) => {
    await search.fill(name)
    await page.waitForFunction(() => {
      const table = document.querySelector('.view:not([hidden]) table')
      return table.getAttribute('aria-busy') === 'false' && table.querySelectorAll('tbody tr').length === 1
    })
    await rows.first().getByRole('button').press('Enter')
    await t.shown()
  }
  const show = async (what) => {
    await aside.getByRole('button', { name: what, exact: true }).press('Enter')
    await status.filter({ hasText: /shown|No preview/ }).waitFor({ state: 'attached' })
    if ((await status.innerText()).startsWith('No preview')) assert.equal(await status.evaluate((e) => e.classList.contains('hide')), false)
    return status.innerText()
  }
  const asked = () => calls.filter((c) => ['Picture', 'Page', 'Text'].includes(c.name)).length
  snapshot('-snapshot')

  await button('Open existing results').press('Enter')
  await nav('Files').click()

  // ---- nothing is opened before a person asks
  await find('holiday.jpg')
  assert.equal(asked(), 0)
  assert.equal(await show('Image'), 'Image shown.')
  const img = aside.getByRole('img')
  await page.waitForFunction(() => document.querySelector('aside canvas')?.dataset.drawn === 'yes')
  // Pixels of the picture, and not only an element of its size.
  const seen = await img.evaluate((c) => [c.width, c.height, ...c.getContext('2d').getImageData(1000, 10, 1, 1).data])
  assert.deepEqual(seen.slice(0, 2), [1024, 768])
  assert.ok(seen[2] > 230 && seen[3] < 20 && seen[5] === 255, seen.join())
  await aside.getByText('Unchanged since analysis').waitFor()
  await aside.getByText('About this preview').click()
  await aside.getByText('has 4,000 × 3,000 pixels').waitFor()
  await aside.getByText('does not prove that it is undamaged').waitFor()
  await aside.getByText('contents equal those that were analysed').waitFor()
  await t.accessible('a picture')
  await aside.getByRole('button', { name: 'Image', exact: true }).press('Enter')
  assert.equal(await img.count(), 0)
  assert.equal(await t.focused(), 'Image')

  // ---- what is missing is said before anything else
  await find('cut.png')
  assert.equal(await show('Image'), 'Image shown, incomplete.')
  await aside.getByText('Part of the picture is missing.').waitFor()
  await find('enormous.png')
  assert.match(await show('Image'), /too large to decode safely/)
  await find('moving.gif')
  await show('Image')
  await aside.getByText('The file holds 300 images. One is shown.').waitFor()

  // ---- text is only text
  await find('notes.txt')
  await show('Text')
  const text = aside.locator('pre')
  assert.equal(await text.innerText(), 'The harbour was quiet.\n\tNobody came.\n<b>not bold</b>')
  await aside.locator('.preview').getByText('File contents', { exact: true }).waitFor()
  await t.accessible('text')
  for (const name of ['page.html', 'drawing.svg']) {
    await find(name)
    await show('Text')
    assert.ok((await text.innerText()).includes('<script>document.title="taken"'), name)
    assert.equal(await aside.locator('svg, script').count(), 0)
  }
  assert.equal(await page.title(), 'File review')
  await find('marks.txt')
  await show('Text')
  assert.ok((await text.innerText()).startsWith('invoice fdp.exe and'))
  await aside.getByText('About this preview').click()
  await aside.getByText('3 characters were left out').waitFor()
  await find('long.txt')
  assert.equal(await show('Text'), 'Text shown, incomplete.')
  await aside.getByText('Only the beginning is shown.').waitFor()
  await find('bomb.docx')
  assert.equal(await show('Text'), 'Text shown, incomplete.')
  await aside.getByText('Extracted text', { exact: true }).waitFor()

  // ---- PDF: a layer of text, pages and fragments
  await find('survey.pdf')
  await show('Text')
  await aside.getByText('Embedded text', { exact: true }).waitFor()
  await aside.getByText('About this preview').click()
  await aside.getByText('an earlier recognition wrote it').waitFor()
  const answer = await show('Page')
  if (answer.includes('not installed')) console.log('pages are not tested, as pdftoppm is not installed')
  else {
    assert.equal(answer, 'Page 1 shown.')
    await aside.getByText('Page 1 of 3').waitFor()
    const next = aside.getByRole('button', { name: 'Next page' })
    await next.focus()
    for (const n of [2, 3]) {
      await page.keyboard.press('Enter')
      await status.filter({ hasText: `Page ${n} shown.` }).waitFor({ state: 'attached' })
      assert.equal(await t.named(), 'Next page')
    }
    assert.equal(await next.getAttribute('aria-disabled'), 'true')
    await t.accessible('a page')
  }
  await find('survey-cut.pdf')
  assert.equal(await show('Text'), 'Text shown, incomplete.')
  await aside.getByText('Recovered fragments', { exact: true }).waitFor()
  await aside.getByText('About this preview').click()
  await aside.getByText('This is not the document.').waitFor()
  await aside.getByText('Fragment 1').waitFor()
  await t.accessible('fragments')
  await find('sound.wav')
  await aside.getByText('None for this kind of file').waitFor()

  // ---- walking through a list: the last file is shown, and the others are
  // not waited for
  await aside.getByLabel('Open automatically').waitFor({ state: 'detached' })
  await find('shot-00')
  await aside.getByLabel('Open automatically').check()
  await search.fill('shot-')
  await t.text('1–40 of 40')
  const before = asked()
  await rows.first().getByRole('button').focus()
  await page.keyboard.press('Enter')
  for (let i = 1; i < 40; i++) {
    await rows.nth(i).getByRole('button').click()
    await page.waitForTimeout(i % 4 ? 20 : 260) // some are long enough to begin
  }
  await status.filter({ hasText: 'Image shown.' }).waitFor({ state: 'attached' })
  await aside.getByText('About this preview').click()
  await aside.getByText('has 1,639 × 1,200 pixels').waitFor()
  assert.equal(await aside.locator('h2').innerText(), await rows.nth(39).locator('.name').innerText())
  console.log('opened while walking through 40 files:', asked() - before)
  assert.ok(asked() - before < 25)

  // ---- a file that changed isn't shown, and one that is gone neither
  await aside.getByLabel('Open automatically').uncheck()
  assert.equal(snapshot('-changes'), '')
  appendFileSync(join(t.dir, 'sources/notes.txt'), '!')
  rmSync(join(t.dir, 'sources/plan.png'))
  await find('notes.txt')
  assert.match(await show('Text'), /changed since the analysis/)
  await find('plan.png')
  assert.match(await show('Image'), /no longer there/)

  // ---- another review begins without previews, and its files don't exist
  await page.setViewportSize({ width: 640, height: 700 })
  await button('Close review').click()
  await button('Open existing results').click()
  await nav('Files').click()
  await rows.first().getByRole('button').click()
  await t.shown()
  assert.equal(await aside.getByRole('checkbox').isChecked(), false)
  assert.match(await show('Text'), /no longer there|another computer/)
  const sent = calls.filter((c) => c.name === 'Picture').map((c) => c.bytes)
  assert.ok(Math.max(...sent) < 2e6)
})
