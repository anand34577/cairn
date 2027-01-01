import { chromium } from '@playwright/test'
import { execFileSync, spawn } from 'node:child_process'
import { mkdirSync } from 'node:fs'
import { resolve } from 'node:path'

export default async function () {
  mkdirSync('test-results', { recursive: true })
  const program = resolve('test-results', process.platform === 'win32' ? 'cairn-test.exe' : 'cairn-test')
  execFileSync('go', ['build', '-o', program, './cmd/cairn'], { cwd: resolve('..'), stdio: 'inherit' })
  const cairn = spawn(program, ['demo'], { env: { ...process.env, CAIRN_NO_BROWSER: '1' } })
  const link = await new Promise<string>((ok, no) => {
    let out = ''
    cairn.stdout.on('data', (d) => { out += d; const m = out.match(/http:\S+#sign-in=\S+/); if (m) ok(m[0]) })
    cairn.stderr.on('data', (d) => { out += d })
    cairn.on('exit', () => no(new Error('Cairn did not start: ' + out)))
  })
  const browser = await chromium.launch({ channel: process.env.CAIRN_TEST_BROWSER ?? 'chrome' })
  const page = await browser.newPage()
  await page.goto(link)
  await page.getByLabel('Your message').waitFor()
  // One finished task, so that every page has something to show.
  await page.getByLabel('Your message').fill('list my files')
  await page.keyboard.press('Enter')
  await page.getByRole('button', { name: 'Copy' }).waitFor()
  await page.context().storageState({ path: 'test-results/signed-in.json' })
  await browser.close()
  return () => { cairn.kill() }
}
