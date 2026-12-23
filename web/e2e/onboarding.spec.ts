import { expect, test } from '@playwright/test'

const launchToken = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'

test('takes an empty installation through generation, preview, and manual Builder completion', async ({ page }) => {
  await page.goto(`/?token=${launchToken}`)
  await expect(page).toHaveURL(/\/getting-started$/)
  await expect(page.getByRole('heading', { name: 'Set up CouchFusion' })).toBeVisible()
  await expect(page.getByRole('radio', { name: 'Off' })).toBeChecked()
  await page.getByRole('textbox', { name: 'Default project root' }).fill('/tmp/Keep my draft')
  page.once('dialog', dialog => dialog.dismiss())
  await page.getByRole('button', { name: 'Pause setup' }).click()
  await expect(page.getByRole('textbox', { name: 'Default project root' })).toHaveValue('/tmp/Keep my draft')
  const { data: before } = await (await page.request.get('/api/v1/onboarding')).json()
  expect(before.status).toEqual('not_started')
  await page.getByRole('radio', { name: 'Codex' }).check()
  await page.getByRole('button', { name: 'Check connection' }).click()
  await expect(page.getByText('Signed in · Codex fixture')).toBeVisible()
  await page.getByRole('textbox', { name: 'Default project root' }).fill('/tmp/My first site')
  await page.locator('[data-section="init"]').click()
  await page.getByRole('textbox', { name: 'Branch', exact: true }).fill('release/base')
  await page.getByRole('button', { name: 'Review changes' }).click()
  let releaseChecks!: () => void
  const checksReady = new Promise<void>((resolve) => { releaseChecks = resolve })
  await page.route('**/api/v1/system/health', async route => {
    await checksReady
    await route.continue()
  }, { times: 1 })
  const checking = page.waitForRequest('**/api/v1/system/health')
  const global = page.waitForRequest(request => request.method() === 'PUT' && request.url().endsWith('/api/v1/config'))
  await page.getByRole('button', { name: 'Save and continue' }).click()
  expect((await global).postDataJSON()).toEqual({
    revision: expect.any(String), agent: { provider: 'codex' },
    workspace: { defaultRoot: '/tmp/My first site' }, repos: { init: { branch: 'release/base' } },
  })
  await checking
  try {
    await expect(page.getByText('Checking local tools and saved progress…')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Prepare local tools' })).toHaveCount(0)
  } finally {
    releaseChecks()
  }
  await expect(page.getByRole('heading', { name: 'Connect workspace' })).toBeFocused()
  await expect(page.getByLabel('Absolute path')).toHaveValue('/tmp/My first site')

  await page.getByLabel('Absolute path').fill('/tmp/couchfusion-e2e-new')
  await page.getByRole('button', { name: 'Review', exact: true }).click()
  await page.route('**/api/v1/workspaces/initialize', async route => {
    const response = await route.fetch()
    const body = await response.json()
    await route.fulfill({ response, json: { data: { ...body.data, status: 'running' } } })
  }, { times: 1 })
  await page.route('**/api/v1/jobs/workspace.initialize-e2e', async route => {
    const response = await route.fetch()
    const body = await response.json()
    if (body.data.status !== 'cancelled') body.data.status = 'running'
    await route.fulfill({ response, json: body })
  })
  const initialized = page.waitForResponse(response => response.url().endsWith('/workspaces/initialize'))
  await page.getByRole('button', { name: 'Initialize now' }).click()
  const response = await initialized
  expect(response.status()).toBe(202)
  expect(response.request().postDataJSON()).toEqual({ root: '/tmp/couchfusion-e2e-new', name: '', layerBranch: 'release/base' })
  await expect(page.getByText('workspace.initialize', { exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Cancel job' }).click()
  await expect(page.getByText('cancelled', { exact: true })).toBeVisible()
  await expect(page.getByText('Final output', { exact: true })).toBeVisible()

  await page.getByRole('tab', { name: 'Register existing' }).click()
  await expect(page.getByLabel('Absolute path')).toHaveValue('/tmp/couchfusion-e2e-new')
  await page.getByLabel('Absolute path').fill('/tmp/couchfusion-e2e-workspace')
  await page.getByLabel('Display name').fill('E2E Workspace')
  await page.getByRole('button', { name: 'Register exact path', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Create or select site' })).toBeFocused()
  await page.getByRole('button', { name: /Shop/ }).click()

  await expect(page.getByRole('heading', { name: 'Run locally' })).toBeVisible()
  await page.getByRole('button', { name: 'Start dev server' }).click()
  await expect(page.getByRole('heading', { name: 'Create and preview' })).toBeVisible()

  await page.getByLabel('Preview an existing component').selectOption({ label: 'Parallax' })
  await page.getByRole('button', { name: 'Use this component' }).click()
  await page.getByRole('button', { name: 'Start preview host' }).click()
  await page.getByRole('button', { name: 'Open fullscreen preview' }).click()
  await expect(page.getByRole('dialog', { name: 'Preview Parallax' })).toBeVisible()
  await page.getByRole('button', { name: 'Close component preview' }).click()
  await expect(page.getByRole('button', { name: 'Confirm preview' })).toBeEnabled()

  const generator = page.getByRole('region', { name: 'Create component with Codex' })
  await generator.getByLabel('Describe the component').fill('Create an editorial testimonial rail with useful defaults')
  await generator.getByRole('button', { name: 'Generate' }).click()
  await generator.getByRole('combobox').selectOption({ label: 'Quiet' })
  await generator.getByRole('button', { name: 'Send answer' }).click()
  await generator.getByRole('button', { name: 'Approve for this generation' }).click()
  await generator.getByRole('button', { name: 'Allow once' }).click()
  await generator.getByRole('button', { name: 'Approve once' }).click()

  await expect(page.locator('.generated-component').getByText('Hero', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Confirm preview' })).toBeDisabled()
  expect((await (await page.request.get('/api/v1/onboarding')).json()).data.existingComponent).toBeFalsy()
  await page.getByRole('button', { name: 'Open fullscreen preview' }).click()
  await expect(page.getByRole('dialog', { name: 'Preview Hero' })).toBeVisible()
  await page.getByRole('button', { name: 'Close component preview' }).click()
  await page.getByRole('button', { name: 'Confirm preview' }).click()

  await expect(page.getByRole('heading', { name: 'Place and verify' })).toBeVisible()
  await page.context().route('http://127.0.0.1:4310/builder/', route => route.fulfill({ status: 200, contentType: 'text/html', body: '<title>Fixture Builder</title>' }))
  const builderOpened = page.waitForEvent('popup')
  await page.getByRole('button', { name: 'Open Content Builder' }).click()
  const builder = await builderOpened
  await expect(builder).toHaveURL(/127\.0\.0\.1:4310\/builder\/$/)
  await builder.close()
  await page.getByLabel(/I saved the homepage/).check()
  await page.getByRole('button', { name: 'Complete getting started' }).click()
  await expect(page.getByText('Your first website is running.')).toBeVisible()

  await page.getByRole('link', { name: 'Open site workbench' }).click()
  await expect(page).toHaveURL(/\/sites\/shop$/)
  await page.goBack()
  await page.reload()
  await expect(page).toHaveURL(/\/getting-started$/)
  await expect(page.getByText('Your first website is running.')).toBeVisible()
  await page.setViewportSize({ width: 390, height: 844 })
  await expect(page.locator('.milestone-mobile-summary')).toBeVisible()

  const restart = page.getByRole('button', { name: 'Start another journey' }).first()
  page.once('dialog', dialog => dialog.accept())
  await restart.click()
  await page.getByRole('button', { name: 'Pause' }).click()
  await expect(page).toHaveURL(/\/$/)
  await page.reload()
  await expect(page).toHaveURL(/\/$/)
  await page.getByRole('button', { name: 'Menu' }).click()
  await page.getByRole('link', { name: 'Resume setup' }).click()
  await expect(page).toHaveURL(/\/getting-started$/)
  await expect(page.getByRole('radio', { name: 'Codex' })).toBeChecked()
  await page.getByRole('radio', { name: 'Off' }).check()
  await page.getByRole('button', { name: 'Review changes' }).click()
  await page.getByRole('button', { name: 'Save and continue' }).click()
  await page.getByRole('button', { name: /E2E Workspace/ }).click()
  await page.getByRole('button', { name: /Shop/ }).click()
  await expect(page.getByRole('heading', { name: 'Create and preview' })).toBeVisible()
  await expect(page.getByText('Coding is off.', { exact: false })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Generate' })).toHaveCount(0)
  await page.getByLabel('Preview an existing component').selectOption({ label: 'Hero' })
  const selection = page.waitForRequest(request => request.method() === 'PATCH' && request.url().endsWith('/api/v1/onboarding'))
  await page.getByRole('button', { name: 'Use this component' }).click()
  expect((await selection).postDataJSON()).toEqual({ action: 'use_existing_component', resourceId: 'hero' })
  await expect(page.locator('.generated-component').getByText('Hero', { exact: true })).toBeVisible()
  await page.reload()
  await expect(page.locator('.generated-component').getByText('Hero', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Confirm preview' })).toBeDisabled()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)

  await page.route('**/api/v1/workspaces/*/sites/*/components', route => route.fulfill({
    json: { data: { status: 'missing', components: [], canRebuild: true } },
  }))
  await page.reload()
  await page.getByRole('button', { name: 'Continue to site' }).click()
  await expect(page).toHaveURL(/\/sites\/shop$/)
  expect((await (await page.request.get('/api/v1/onboarding')).json()).data.status).toBe('paused')
})
