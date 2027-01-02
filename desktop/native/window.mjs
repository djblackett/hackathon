// The real window on Windows for scripts that look at it: WebView2 listens on a
// port of this computer, and Playwright connects to it. Only the build with the tag
// inspect can do that, see inspect.go. Start with quiet.exe, with made-up files only.
import { execFileSync, spawn } from 'node:child_process'
import { mkdirSync } from 'node:fs'
import { createServer } from 'node:net'
import { dirname, join, resolve } from 'node:path'
import { fileURLToPath } from 'node:url'
import { chromium } from 'playwright-core'

const here = dirname(fileURLToPath(import.meta.url))
const free = () => new Promise((done) => { const s = createServer().listen(0, '127.0.0.1', () => { const { port } = s.address(); s.close(() => done(port)) }) })

export async function start(exe, profile, env = {}) {
  mkdirSync(profile, { recursive: true })
  const port = await free()
  const program = spawn(resolve(exe), [], { cwd: dirname(resolve(exe)), stdio: 'ignore', env: { ...process.env, ...env, LOCALAPPDATA: resolve(profile), REVIEW_INSPECT_PORT: String(port) } })
  const over = new Promise((done) => program.once('exit', done))
  let browser
  for (let i = 0; !browser; i++) {
    try {
      browser = await chromium.connectOverCDP(`http://127.0.0.1:${port}`, { timeout: 3000 })
    } catch (e) {
      if (i > 60) throw e
      await new Promise((done) => setTimeout(done, 200))
    }
  }
  let page
  for (let i = 0; !page && i < 100; i++) {
    page = browser.contexts()[0]?.pages().find((p) => !p.url().startsWith('about:'))
    if (!page) await new Promise((done) => setTimeout(done, 100))
  }
  page.setDefaultTimeout(8000)
  const shell = (...args) => execFileSync('powershell', ['-NoProfile', '-ExecutionPolicy', 'Bypass', '-File', join(here, 'dialog.ps1'), '-Id', String(program.pid), ...args], { encoding: 'utf8' }).trim()
  return {
    program, browser, page, over,
    answer: (path) => shell('-Path', path), // the dialog that is open
    frame: (file) => shell('-Frame', file),
    end: async () => {
      await browser.close().catch(() => {})
      program.kill()
      await over
    },
  }
}
