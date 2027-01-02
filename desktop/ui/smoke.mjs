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
     case 'Home':return {Recent:[{ID:1,Title:'<b>past</b>\u202e',Dir:'<img src=x>',state:'<i>s</i>',roots:['<u>r</u>'],CanOpen:true}],Job:0,Settings:{}}
     case 'KeepInterface':return s
     case 'Open':return {Session:++session,Complete:true,Roots:['<iframe src="https://example.com">']}
     case 'Close':return
     case 'Files':
      if(q.text==='slow')await new Promise(done=>setTimeout(done,400))
      return {total:100000,offset:q.offset,items:Array.from({length:q.limit},(_,i)=>({
       id:String(i+q.offset),path:'<img src=x>写真'+q.text+(i+q.offset),proposed:'invoice',format:'jpeg',bytes:1,review:'<i>later</i>',finding:'later'
      }))}
     case 'Inspect':return {Row:{id:s,path:'<img src=x>'+s,bytes:1},Support:['<script>alert(1)</script>'],Kins:{part:1},OffersInAll:1,
      Offers:[{Name:'<b>name</b>\u202e',Use:'later use',Source:{},Link:'relation-1',Relation:'<i>later</i>',Strength:'<u>s</u>',Why:'<style>*{display:none}</style>'}]}
     case 'Related':return {total:1,offset:0,items:[{id:'relation-1',type:'<iframe src=x>',strength:'<u>s</u>',role:'from',files:1}]}
     case 'Overview':return {files:100000,types:{'<img src=x>':3},own:1,borrowed:0,unnamed:2,review:{check:1},damaged:1,notRead:1,unreadable:0,notExamined:0,reasons:[{why:'<b>why</b>\\u202e',files:1}],
      equal:{groups:0,files:0,extra:0,stored:0,unlooked:0},gaps:[{report:'<i>r</i>',what:'<script>alert(2)</script>'}],parts:[{part:'<u>p</u>',state:'broken',detail:'<img src=x>',help:'<a href=x>'}]}
     case 'Families':return {total:1,offset:0,items:[{id:'versions-1',title:'<img src=x>t',first:'<b>p</b>',files:2,order:'<i>o</i>',reading:{what:'versions',strength:'<u>s</u>'},conflicts:['<b>c</b>']}]}
     case 'Family':return {family:{id:'versions-1',title:'<img src=x>t',first:'<b>p</b>',files:2,order:'<i>o</i>',reading:{what:'x',strength:'<u>s</u>',because:['<script>b</script>']},conflicts:['<b>c</b>']},
      first:{},ordered:0,pairs:1,steps:1,silent:0,members:{total:1,offset:0,items:[{file:{id:'1',path:'<img src=x>'},says:'<b>1</b>',steps:1,with:[{id:'relation-1',type:'<b>t</b>',strength:'<u>s</u>',role:'from',files:1}]}]}}
     case 'FamilySteps':return {total:1,offset:0,items:[{earlier:{id:'1',path:'<img src=x>'},later:{},because:['<style>*{display:none}</style>']}]}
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
    const open = page.getByRole('button', { name: 'Open existing results' })
    await open.waitFor()
    const ready = performance.now()
    await page.getByText('<b>past</b>[U+202e]').waitFor()
    await open.press('Enter')
    await page.getByText('<script>alert(2)</script>').waitFor()
    await page.getByText('<b>why</b>[U+202e]').first().waitFor()
    // No report about relations or collections, so their choices have no answer.
    await page.getByText('This review holds no report about relations').waitFor()
    await page.getByRole('navigation').getByRole('button', { name: 'Versions' }).click()
    await page.getByText('<img src=x>t').first().click()
    await page.getByText('Evidence', { exact: true }).click()
    await page.getByText('<script>b</script>').waitFor()
    await page.getByText('Basis of the order').click()
    await page.getByText('<style>*{display:none}</style>').waitFor()
    await page.getByRole('navigation').getByRole('button', { name: 'Files' }).click()
    assert.equal(await page.getByRole('option', { name: 'In no collection' }).count(), 0)
    const first = page.locator('.view:not([hidden]) tbody button').first()
    await first.waitFor()
    const rows = performance.now()
    assert.equal(await page.locator('.view:not([hidden]) tbody tr').count(), 50)
    await first.press('ArrowDown')
    await page.keyboard.press('Enter')
    await page.getByText('<script>alert(1)</script>').waitFor()
    await page.getByText('<b>name</b>[U+202e]').waitFor()
    await page.getByText('Has the relation “<iframe src=x>” with').waitFor()
    await page.getByText('Why this name, and its limits').click()
    await page.getByText('<style>*{display:none}</style>').first().waitFor()
    const metrics = await page.evaluate(async () => {
      const box = document.querySelector('.view:not([hidden]) .scroll')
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
    await page.locator('.view:not([hidden])').getByRole('button', { name: 'Next', exact: true }).click()
    await page.getByText('<img src=x>写真50', { exact: true }).waitFor()
    const input = page.locator('.view:not([hidden])').getByRole('searchbox')
    await first.press('Enter')
    await page.keyboard.press('ArrowRight')
    assert.equal(await page.evaluate(() => document.activeElement.id), 'evidence')
    await page.keyboard.press('Escape')
    assert.equal(await first.evaluate((b) => document.activeElement === b), true)
    await page.getByText('<script>alert(1)</script>', { exact: true }).first().waitFor()
    assert.equal(await page.locator('script:not([src])').count(), 0)
    await page.locator('.view:not([hidden]) thead button').first().press('Enter')
    await page.locator('.view:not([hidden]) th[aria-sort=descending]').waitFor()
    await first.waitFor()
    const separator = page.locator('.view:not([hidden])').getByRole('separator').first()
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
    await page.getByRole('button', { name: 'Close review' }).click()
    await open.click()
    await page.getByRole('navigation').getByRole('button', { name: 'Files' }).click()
    await first.waitFor()
    await page.waitForTimeout(450)
    assert.doesNotMatch(await first.innerText(), /slow/)
    assert.equal(await page.locator('iframe,img,style,b:has-text("name"),a').count(), 0)
    assert.deepEqual(requests, [])
    assert.deepEqual(errors, [])
  }
} finally {
  await browser.close()
}
