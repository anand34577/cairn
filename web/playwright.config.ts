import { defineConfig } from '@playwright/test'

// The tests use the browser that is installed, and Cairn's own demo with invented accounts.
export default defineConfig({
  testDir: './test', globalSetup: './test/start.ts', timeout: 30_000, workers: 4, reporter: 'list',
  use: { actionTimeout: 10_000, baseURL: 'http://127.0.0.1:8788', channel: process.env.CAIRN_TEST_BROWSER ?? 'chrome', storageState: 'test-results/signed-in.json', screenshot: 'only-on-failure' },
})
