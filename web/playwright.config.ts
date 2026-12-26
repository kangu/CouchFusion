import { defineConfig } from '@playwright/test'

export default defineConfig({
  testDir: './e2e',
  testIgnore: ['**/fixtures/**', 'hmr.spec.ts', 'component-preview.spec.ts', 'agent-component-generation.spec.ts', 'onboarding.spec.ts', 'homepage.spec.ts', 'managed-control-plane.spec.ts'],
  timeout: 30_000,
  fullyParallel: false,
  workers: 1,
  outputDir: 'output/playwright',
  reporter: [['list']],
  use: {
    baseURL: 'http://127.0.0.1:4178',
    browserName: 'chromium',
    launchOptions: process.env.CF_TEST_CHROMIUM ? { executablePath: process.env.CF_TEST_CHROMIUM } : {},
    trace: 'retain-on-failure',
    screenshot: 'only-on-failure',
  },
  webServer: {
    command: 'cd .. && go run ./internal/web/testserver',
    url: 'http://127.0.0.1:4178',
    reuseExistingServer: false,
    timeout: 30_000,
  },
})
