// Run after npm run build with Playwright installed. All resources are intercepted in memory.
import { chromium } from 'playwright'
import assert from 'node:assert/strict'
const browser = await chromium.launch({ executablePath: process.env.CHROME })
try {
  const page = await browser.newPage()
  page.setDefaultTimeout(4000)
  const requests = []
  const errors = []
  page.on('pageerror', (e) => errors.push(e.message))
  const assets = { '/': 'ui/index.html', '/style.css': 'ui/style.css', '/app.js': 'out/app.js' }
  await page.route('**/*', (r) => {
    const u = new URL(r.request().url())
    if (u.origin === 'https://review.invalid') {
      if (u.pathname === '/wails/runtime.js')
        return r.fulfill({
          contentType: 'text/javascript',
          body: `
   let session=0
   export const Call={async ByName(name,s,q,kin,w){
    switch(name.split('.').at(-1)){
     case 'Open':return {Session:++session,Complete:true,Roots:['<iframe src="https://example.com">']}
     case 'Close':return
     case 'Files':
      if(q.text==='slow')await new Promise(done=>setTimeout(done,400))
      return {total:100000,offset:q.offset,items:Array.from({length:q.limit},(_,i)=>({
       id:String(i+q.offset),path:'<img src=x>写真'+q.text+(i+q.offset),proposed:'invoice',format:'jpeg'
      }))}
     case 'Inspect':return {Row:{id:s,path:'<img src=x>'+s,bytes:1},Support:['<script>alert(1)</script>'],Kins:{part:1},OffersInAll:1,
      Offers:[{Name:'<b>name</b>\u202e',Use:'later use',Source:{},Link:'relation-1',Relation:'<i>later</i>',Strength:'<u>s</u>',Why:'<style>*{display:none}</style>'}]}
     case 'Related':return {total:1,offset:0,items:[{id:'relation-1',type:'<iframe src=x>',strength:'<u>s</u>',role:'from',files:1}]}
     default:throw Error('unbound')
    }
   }}`,
        })
      if (Object.hasOwn(assets, u.pathname)) return r.fulfill({ path: assets[u.pathname] })
    }
    requests.push(u.pathname)
    return r.abort()
  })
  for (let i = 0; i < 3; i++) {
    const start = performance.now()
    await page.goto('https://review.invalid')
    const open = page.locator('header button')
    await open.waitFor()
    const ready = performance.now()
    await open.press('Enter')
    const first = page.locator('tbody button').first()
    await first.waitFor()
    const rows = performance.now()
    assert.equal(await page.locator('tbody tr').count(), 50)
    await first.press('ArrowDown')
    await page.keyboard.press('Enter')
    await page.getByText('<script>alert(1)</script>').waitFor()
    await page.getByText('<b>name</b>[U+202e]').waitFor()
    await page.getByText('has the relation “<iframe src=x>” with').waitFor()
    const metrics = await page.evaluate(async () => {
      const box = document.querySelector('.scroll')
      const frames = []
      let last = performance.now()
      for (let i = 0; i < 60; i++) {
        box.scrollTop += 12
        const now = await new Promise(requestAnimationFrame)
        frames.push(now - last)
        last = now
      }
      return [frames.filter((x) => x > 25).length, performance.memory?.usedJSHeapSize]
    })
    console.log(
      'ready, rows after open (ms), slow frames, heap bytes',
      ready - start,
      rows - ready,
      ...metrics,
    )
    await page.getByText('Next', { exact: true }).click()
    await page.getByText('<img src=x>写真50', { exact: true }).waitFor()
    const input = page.getByRole('searchbox')
    await first.press('Enter')
    await page.keyboard.press('ArrowRight')
    assert.equal(await page.evaluate(() => document.activeElement.id), 'evidence')
    await page.keyboard.press('Escape')
    assert.equal(await first.evaluate((b) => document.activeElement === b), true)
    await page.getByText('<script>alert(1)</script>', { exact: true }).waitFor()
    assert.equal(await page.locator('script:not([src])').count(), 0)
    await page.locator('thead button').first().press('Enter')
    await page.locator('th[aria-sort=descending]').waitFor()
    await first.waitFor()
    const separator = page.getByRole('separator').first()
    const width = Number(await separator.getAttribute('aria-valuenow'))
    await separator.press('ArrowRight')
    assert.equal(Number(await separator.getAttribute('aria-valuenow')), width + 20)
    await page.setViewportSize({ width: 650, height: 450 })
    assert.equal(await page.evaluate(() => document.body.scrollWidth <= innerWidth), true)
    await page.setViewportSize({ width: 1280, height: 720 })
    await input.fill('slow')
    await page.waitForTimeout(165)
    await input.fill('fast')
    await page.waitForTimeout(500)
    assert.match(await first.innerText(), /fast0/)
    await input.fill('slow')
    await page.waitForTimeout(160)
    await open.click()
    await open.click()
    await first.waitFor()
    await page.waitForTimeout(450)
    assert.doesNotMatch(await first.innerText(), /slow/)
    assert.equal(await page.locator('iframe,img,style,b:has-text("name")').count(), 0)
    assert.deepEqual(requests, [])
    assert.deepEqual(errors, [])
  }
} finally {
  await browser.close()
}
