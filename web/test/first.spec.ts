import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'
import { spawn } from 'node:child_process'
import { mkdirSync, rmSync } from 'node:fs'
import { resolve } from 'node:path'

test('the very first start, on a small phone', async ({ browser }) => {
  const home = resolve('test-results/fresh')
  rmSync(home, { recursive: true, force: true })
  mkdirSync(home + '/data', { recursive: true })
  mkdirSync(home + '/Trip', { recursive: true })
  const cairn = spawn(resolve('test-results', process.platform === 'win32' ? 'cairn-test.exe' : 'cairn-test'), ['serve'], { env: { ...process.env, CAIRN_HOME: home + '/data', CAIRN_CHANNELS_WEB_LISTEN: '127.0.0.1:8789', HOME: home, USERPROFILE: home } })
  try {
    const link = await new Promise<string>((ok) => { let out = ''; cairn.stdout.on('data', (d) => { out += d; const m = out.match(/http:\S+#sign-in=\S+/); if (m) ok(m[0]) }) })
    const context = await browser.newContext({ viewport: { width: 320, height: 640 }, storageState: { cookies: [], origins: [] } })
    const page = await context.newPage()
    const check = async () => {
      expect((await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()).violations).toEqual([])
      expect(await page.evaluate(() => document.documentElement.scrollWidth - innerWidth)).toBeLessThanOrEqual(1)
    }
    await page.goto(link)
    await page.getByText('Not sure which one?').click()
    await expect(page.getByText(/free and private/)).toBeVisible()
    await check()
    await page.getByRole('radio', { name: /^Just look around/ }).check()
    await page.getByRole('button', { name: 'Start talking' }).click()
    await expect(page.getByRole('heading', { name: 'What may it touch first?' })).toBeVisible()
    await expect(page.getByRole('radio', { name: /Only the web/ })).toBeChecked()
    await page.getByRole('radio', { name: /one folder/ }).check()
    await page.getByRole('button', { name: 'Trip', exact: true }).click()
    await check()
    await page.screenshot({ path: 'test-results/pages/first-start.png', fullPage: true })
    await page.getByRole('button', { name: 'Share this folder' }).click()
    await expect(page.getByText(/can now use .*Trip/)).toBeVisible()
    await page.getByRole('button', { name: 'Start talking' }).click()
    await page.getByLabel('Your message').fill('hello')
    await page.getByRole('button', { name: 'Send' }).click()
    await expect(page.getByText('practice reply').first()).toBeVisible()
    await page.goto('http://127.0.0.1:8789/')
    await expect(page.getByLabel('Your message')).toBeVisible()
    await context.close()
  } finally { cairn.kill() }
})
