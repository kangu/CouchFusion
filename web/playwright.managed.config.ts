import { defineConfig } from '@playwright/test'

// The Python fixture creates a private database, two free server ports and a
// one-use login link. Never run this suite against a configured VPS.
if (!process.env.CF_TEST_ORIGIN || !process.env.CF_TEST_LINK) {
  throw new Error('Start this suite with server/tests/smoke/workbench.py')
}

export default defineConfig({
  testDir: './e2e',
  testMatch: 'managed-control-plane.spec.ts',
  timeout: 60_000,
  workers: 1,
  outputDir: 'output/playwright-managed',
  reporter: [['list']],
  use: {
    baseURL: process.env.CF_TEST_ORIGIN,
    browserName: 'chromium',
    launchOptions: process.env.CF_TEST_CHROMIUM ? { executablePath: process.env.CF_TEST_CHROMIUM } : {},
    screenshot: 'only-on-failure',
  },
})
