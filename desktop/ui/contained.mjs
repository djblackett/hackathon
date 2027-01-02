// The same page with contained previews, which need a static build on Linux, and
// with a build that can't restrict anything, which has to refuse.
//   npm run build && node ui/contained.mjs
import assert from 'node:assert/strict'
import { run } from './harness.mjs'

process.env.FILE_REVIEW_CONTAINED = '1'
for (const [cgo, works] of [
  ['0', true],
  ['1', false],
]) {
  process.env.CGO_ENABLED = cgo
  await run([{ sources: 'sources' }], async ({ shown, page, aside, rows, search, button, nav, accessible }) => {
    const status = aside.locator('.preview [role=status]')
    const show = async (name, what) => {
      await search.fill(name)
      await page.waitForFunction(() => {
        const table = document.querySelector('.view:not([hidden]) table')
        return table.getAttribute('aria-busy') === 'false' && table.querySelectorAll('tbody tr').length === 1
      })
      await rows.first().getByRole('button').press('Enter')
      await shown()
      await aside.getByRole('button', { name: what, exact: true }).press('Enter')
      await status.filter({ hasText: /shown|No preview/ }).waitFor({ state: 'attached' })
      return status.innerText()
    }
    await button('Open existing results').press('Enter')
    await nav('Files').click()
    if (works) {
      assert.equal(await show('holiday.jpg', 'Image'), 'Image shown.')
      await aside.getByText('About this preview').click()
      await aside.getByText('Made by a restricted process').waitFor()
      await accessible('a contained picture')
      assert.equal(await show('notes.txt', 'Text'), 'Text shown.')
      await aside.getByText('About this preview').click()
      await aside.getByText('Made by a restricted process').waitFor()
      await button('Settings').click()
      await page.getByText('Contained mode is on: made by restricted processes. Not available:').waitFor()
      await button('Done').click()
      assert.match(await show('survey-cut.pdf', 'Text'), /Recovery of fragments is unavailable/)
      assert.match(await show('survey.pdf', 'Page'), /no restricted reader for this here/)
    } else {
      assert.match(await show('holiday.jpg', 'Image'), /no restricted reader for this here/)
      await aside.getByText('can’t start, so previews are off').waitFor()
      assert.match(await show('notes.txt', 'Text'), /no restricted reader for this here/)
    }
    // An analysis is never contained. It says so, and starts only after a word.
    await button('Close review').click()
    await button('Analyse a folder').click()
    await button('Check before starting').click()
    await page.getByText('it covers previews only, not an analysis').waitFor()
    await page.getByText(/^74 files/).waitFor()
    assert.equal(await button('Start analysis').isDisabled(), true)
    await accessible('the question of trust')
    await page.getByRole('checkbox', { name: 'I trust these files' }).check()
    await button('Start analysis').click()
    await page.getByRole('heading', { level: 2, name: 'Analysis is running' }).waitFor()
    await button('Stop analysis').click()
    await page.getByRole('heading', { level: 2, name: 'Analysis stopped before its end' }).waitFor({ timeout: 15_000 })
  }, { choose: ['sources'] })
  console.log(works ? 'contained previews work and say so' : 'a build without restrictions refuses')
}
