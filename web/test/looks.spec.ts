import AxeBuilder from '@axe-core/playwright'
import { expect, test } from '@playwright/test'

const pages = ['/', '/today', '/today/scheduled', '/today/history', '/agents', '/skills', '/tools', '/memory', '/you', '/connections', '/connections/services', '/connections/phone', '/connections/plugins', '/connections/health',
  '/settings', '/settings/people', '/settings/folders', '/settings/data', '/settings/program']
test.describe.configure({ mode: 'parallel' })
for (const colorScheme of ['light', 'dark'] as const) for (const half of [0, 1]) {
  test(`every page is readable and fits a small phone, ${colorScheme}, part ${half + 1}`, async ({ browser }) => {
    test.setTimeout(90_000)
    const context = await browser.newContext({ colorScheme, viewport: { width: 320, height: 640 }, storageState: 'test-results/signed-in.json', baseURL: 'http://127.0.0.1:8788' })
    const page = await context.newPage()
    const errors: string[] = []
    page.on('console', (m) => { if (m.type() === 'error') errors.push(m.text()) })
    page.on('pageerror', (e) => errors.push(String(e)))
    const problems: string[] = []
    const look = async (where: string) => {
      await page.waitForLoadState('networkidle').catch(() => {})
      const wide = await page.evaluate(() => { const m = document.getElementById('main')!; return Math.max(m.scrollWidth - m.clientWidth, document.documentElement.scrollWidth - innerWidth) })
      if (wide > 1) problems.push(`${where} is ${wide} px too wide`)
      const found = await new AxeBuilder({ page }).withTags(['wcag2a', 'wcag2aa', 'wcag21aa', 'wcag22aa']).analyze()
      for (const v of found.violations) problems.push(`${where}: ${v.id} ${v.nodes.slice(0, 3).map((n) => n.target + ' ' + n.failureSummary).join(' | ')}`)
    }
    for (const p of pages.filter((_, i) => i % 2 === half)) {
      await page.goto(p)
      await page.getByRole('main').locator('h1, p').first().waitFor()
      await look(p)
      if (colorScheme === 'light') await page.screenshot({ path: `test-results/pages/${p.slice(1).replaceAll('/', '-') || 'chat'}.png` })
    }
    if (half === 0) {
      await page.goto('/agents')
      await page.getByRole('link', { name: 'What it sees' }).first().click()
      await page.getByRole('heading', { name: 'What it is told' }).waitFor()
      await look('sees')
      await page.goto('/skills')
      for (const name of ['Ready-made skills', 'Import a skill', 'Write a skill']) {
        await page.getByRole('button', { name, exact: true }).click()
        await look(name)
        if (colorScheme === 'light') await page.screenshot({ path: `test-results/pages/skills-${name.split(' ')[0]}.png` })
        await page.getByRole('button', { name: /^(Close|Cancel)$/ }).last().click()
      }
      await page.getByRole('button', { name: 'Who may use it' }).first().click()
      await look('who')
    } else {
      await page.goto('/')
      await page.getByLabel('Your message').fill('/')
      await page.getByRole('option').first().waitFor()
      await look('commands')
      if (colorScheme === 'light') await page.screenshot({ path: 'test-results/pages/commands.png' })
      await page.getByLabel('Your message').fill('hello')
      await page.getByRole('button', { name: 'Send' }).click()
      await page.getByRole('button', { name: 'Answer again' }).waitFor()
      await page.getByRole('button', { name: 'This chat' }).first().click()
      await page.getByRole('meter').waitFor()
      for (const s of await page.getByRole('dialog').locator('summary').all()) await s.click()
      await look('this chat')
      if (colorScheme === 'light') await page.screenshot({ path: 'test-results/pages/this-chat.png' })
    }
    await page.goto('/today/history')
    await page.locator('main a[href^="/task/"]').first().click()
    await page.locator('main ol li').first().waitFor()
    await look('story')
    expect(problems).toEqual([])
    expect(errors).toEqual([])
    await context.close()
  })
}

