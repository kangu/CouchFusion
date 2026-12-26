import { defineConfig } from '@playwright/test'
import base from './playwright.config'

export default defineConfig({
  ...base,
  testMatch: 'homepage.spec.ts',
  testIgnore: [],
  outputDir: 'output/playwright-homepage',
  webServer: {
    command: 'cd .. && COUCHFUSION_HOMEPAGE_E2E=1 go run ./internal/web/testserver',
    url: 'http://127.0.0.1:4178',
    reuseExistingServer: false,
    timeout: 45_000,
  },
})
