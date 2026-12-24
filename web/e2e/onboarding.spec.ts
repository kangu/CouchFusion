import { expect, test } from '@playwright/test'

const launchToken = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'

test('takes an empty installation through generation, preview, and manual Builder completion', async ({ page }) => {
  await page.goto(`/?token=${launchToken}`)
  await expect(page).toHaveURL(/\/getting-started$/)
  await expect(page.getByRole('heading', { name: 'Set up CouchFusion' })).toBeVisible()
  const sidebar = page.getByRole('complementary', { name: 'Workbench navigation' })
  await sidebar.getByRole('link', { name: 'Settings', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Global settings' })).toBeVisible()
  await sidebar.getByRole('link', { name: 'Getting started', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Set up CouchFusion' })).toBeVisible()
  await expect(page.getByRole('radio', { name: 'Off' })).toBeChecked()
  await page.getByRole('textbox', { name: 'Default project root' }).fill('/tmp/Keep my draft')
  page.once('dialog', dialog => dialog.dismiss())
  await page.getByRole('button', { name: 'Pause setup' }).click()
  await expect(page.getByRole('textbox', { name: 'Default project root' })).toHaveValue('/tmp/Keep my draft')
  const { data: before } = await (await page.request.get('/api/v1/onboarding')).json()
  expect(before.status).toEqual('not_started')
  await expect(page.getByRole('radio', { name: 'Bun', exact: true })).toBeChecked()
  await page.getByRole('radio', { name: 'Node.js with npm' }).check()
  await page.getByRole('radio', { name: 'Codex' }).check()
  await page.getByRole('button', { name: 'Check connection' }).click()
  await expect(page.getByText('Signed in · Codex fixture')).toBeVisible()
  await page.getByRole('textbox', { name: 'Default project root' }).fill('/tmp/My first site')
  await page.locator('[data-section="init"]').click()
  await page.getByRole('textbox', { name: 'Branch', exact: true }).fill('release/base')
  await page.getByRole('button', { name: 'Review changes' }).click()
  let releaseChecks!: () => void
  const checksReady = new Promise<void>((resolve) => { releaseChecks = resolve })
  const installs: string[] = []
  page.on('request', request => {
    if (request.url().endsWith('/install')) installs.push(new URL(request.url()).pathname)
  })
  await page.route('**/api/v1/system/health', async route => {
    await checksReady
    const response = await route.fetch()
    const { data } = await response.json()
    if (!installs.length) data.git = { available: false, installMethod: 'apt' }
    if (installs.length < 2) {
      data.bun = { available: false, installMethod: 'bun' }
      data.couchdb = { available: false, installMethod: 'apt' }
    }
    await route.fulfill({ response, json: { data } })
  }, { times: 3 })
  const checking = page.waitForRequest('**/api/v1/system/health')
  const global = page.waitForRequest(request => request.method() === 'PUT' && request.url().endsWith('/api/v1/config'))
  await page.getByRole('button', { name: 'Save and continue' }).click()
  expect((await global).postDataJSON()).toEqual({
    revision: expect.any(String), agent: { provider: 'codex' },
    workspace: { defaultRoot: '/tmp/My first site', runtime: 'node' }, repos: { init: { branch: 'release/base' } },
  })
  await checking
  try {
    await expect(page.getByText('Checking local tools and saved progress…')).toBeVisible()
    await expect(page.getByRole('heading', { name: 'Prepare local tools' })).toHaveCount(0)
  } finally {
    releaseChecks()
  }
  const git = page.getByRole('button', { name: 'Set up Git' })
  await expect(page.locator('.health-card').filter({ hasText: 'Node.js' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Set up Bun' })).toHaveCount(0)
  await git.press('Enter')
  expect(await page.locator('.repair-confirm').evaluate(node => node.clientWidth)).toBeGreaterThan(240)
  await expect(page.getByRole('button', { name: 'Back', exact: true })).toBeFocused()
  await page.keyboard.press('Escape')
  await expect(git).toBeFocused()
  expect(installs).toHaveLength(0)
  await git.click()
  let healthOffline = true
  await page.route('**/api/v1/system/health', route => healthOffline ? route.fulfill({
    status: 503, json: { error: { code: 'unavailable', message: 'Health temporarily unavailable' } },
  }) : route.fallback())
  await page.getByRole('button', { name: 'Install Git' }).click()
  await expect(page.locator('.activity-card')).toContainText('Reconnecting')
  await expect(page.locator('.health-card').filter({ hasText: 'Git' })).toContainText('Reconnecting')
  await expect(git).toHaveCount(0)
  healthOffline = false
  await expect(page.locator('.health-card').filter({ hasText: 'Git' })).toContainText('Available')
  expect(installs).toHaveLength(1)
  await page.setViewportSize({ width: 390, height: 844 })
  await page.getByRole('button', { name: 'Set up CouchDB' }).click()
  let reveals = 0
  const fixture = 'fixture-only-'.repeat(4)
  await page.route('**/api/v1/jobs/*/secret/consume', async route => {
    reveals++
    await route.fulfill({ json: { data: { secret: fixture } } })
  })
  let releaseInstall!: () => void
  const packageReady = new Promise<void>((resolve) => { releaseInstall = resolve })
  await page.route('**/api/v1/system/dependencies/couchdb/install', async route => {
    const response = await route.fetch()
    const { data } = await response.json()
    await page.route(`**/api/v1/jobs/${data.id}`, async poll => {
      await packageReady
      await poll.continue()
    }, { times: 1 })
    data.status = 'running'
    delete data.completedAt
    data.events = Array.from({ length: 14 }, (_, index) => ({
      id: index + 1, code: 'couchdb.download', time: data.startedAt, text: 'Downloading CouchDB', percent: 3 * (index + 1),
    }))
    await route.fulfill({ response, json: { data } })
  }, { times: 1 })
  await page.getByRole('button', { name: 'Install CouchDB' }).click()
  try {
    const card = page.locator('.health-card').filter({ hasText: 'CouchDB' })
    await expect(card).toContainText('Installing')
    await expect(card).not.toContainText('Missing')
    await expect(page.getByRole('progressbar', { name: 'Downloading CouchDB' })).toHaveAttribute('value', '42')
    await expect(page.getByLabel('Activity log')).toContainText('42%')
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
    const output = page.getByLabel('Activity log').locator('pre')
    const gap = () => output.evaluate(el => el.scrollHeight - el.clientHeight - el.scrollTop)
    await expect.poll(gap).toBeLessThan(2)
    await page.setViewportSize({ width: 1440, height: 760 })
    await expect.poll(gap).toBeLessThan(2)
    await output.evaluate(el => { el.scrollTop = 0 })
    await expect.poll(gap).toBeGreaterThan(40)
    await page.setViewportSize({ width: 390, height: 844 })
    await expect.poll(gap).toBeGreaterThan(40)
  } finally {
    releaseInstall()
  }
  await expect(page.getByRole('heading', { name: 'Connect workspace' })).toBeFocused()
  await expect(page.getByRole('heading', { name: 'Connect workspace' })).toBeInViewport()
  expect(installs).toEqual(['/api/v1/system/dependencies/git/install', '/api/v1/system/dependencies/couchdb/install'])
  expect(reveals).toBe(0)
  await page.getByRole('button', { name: 'Show password once' }).click()
  await expect(page.getByText(fixture)).toBeVisible()
  await expect(page.getByRole('button', { name: 'Dismiss password' })).toBeFocused()
  expect(await page.evaluate(() => JSON.stringify([sessionStorage, localStorage]))).not.toContain(fixture)
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  await page.keyboard.press('Escape')
  await expect(page.getByText(fixture)).toHaveCount(0)
  expect(reveals).toBe(1)
  await page.setViewportSize({ width: 1280, height: 720 })
  await expect(page.getByLabel('Absolute path')).toHaveValue('/tmp/My first site')
  const initialize = page.getByRole('tab', { name: 'Initialize new' })
  const register = page.getByRole('tab', { name: 'Register existing' })
  const ink = await page.getByRole('heading', { name: 'Connect workspace' }).evaluate(el => getComputedStyle(el).color)
  await expect.soft(register).toHaveCSS('color', ink)
  await initialize.press('ArrowRight')
  await expect(register).toBeFocused()
  await expect(page.getByRole('tabpanel', { name: 'Register existing' })).toBeVisible()
  await expect(initialize).toHaveCSS('color', ink)
  await register.press('Home')
  await expect(initialize).toBeFocused()
  await expect(page.getByRole('tabpanel', { name: 'Initialize new' })).toBeVisible()

  await page.getByLabel('Absolute path').fill('/tmp/couchfusion-e2e-new')
  await page.getByRole('button', { name: 'Review', exact: true }).click()
  let initializations = 0
  await page.route('**/api/v1/workspaces/initialize', async route => {
    initializations++
    const response = await route.fetch()
    const body = await response.json()
    await route.fulfill({ response, json: { data: { ...body.data, status: 'running' } } })
  })
  await page.route('**/api/v1/jobs/workspace.initialize-e2e', async route => {
    const response = await route.fetch()
    const body = await response.json()
    if (body.data.status !== 'cancelled') body.data.status = 'running'
    body.data.workspaceId = '/tmp/couchfusion-e2e-new'
    await route.fulfill({ response, json: body })
  })
  const initialized = page.waitForResponse(response => response.url().endsWith('/workspaces/initialize'))
  await page.getByRole('button', { name: 'Initialize now' }).evaluate(node => {
    const button = node as HTMLButtonElement
    button.click()
    button.click()
  })
  const response = await initialized
  expect(response.status()).toBe(202)
  expect(response.request().postDataJSON()).toEqual({ root: '/tmp/couchfusion-e2e-new', name: '', layerBranch: 'release/base' })
  await expect.poll(async () => (await (await page.request.get('/api/v1/onboarding')).json()).data.activeJobId).toBe('workspace.initialize-e2e')
  let progressOffline = true
  await page.route('**/api/v1/jobs/workspace.initialize-e2e', route => progressOffline ? route.fulfill({
    status: 503, json: { error: { code: 'unavailable', message: 'Connection lost' } },
  }) : route.fallback())
  await page.reload()
  await expect(page.getByText(/Reconnecting to your job/)).toBeVisible()
  progressOffline = false
  await expect(page.locator('.activity-card')).toContainText('/tmp/couchfusion-e2e-new')
  expect(initializations).toBe(1)
  await page.getByRole('button', { name: 'Cancel job' }).click()
  await expect(page.getByText('Cancelled', { exact: true })).toBeVisible()
  await expect(page.getByText('Final output', { exact: true })).toBeVisible()

  await register.click()
  await expect(page.getByLabel('Absolute path')).toHaveValue('/tmp/couchfusion-e2e-new')
  await page.getByLabel('Absolute path').fill('/tmp/couchfusion-e2e-workspace')
  await page.getByLabel('Display name').fill('E2E Workspace')
  await page.getByRole('button', { name: 'Register exact path', exact: true }).click()
  await expect(page.getByRole('heading', { name: 'Create or select site' })).toBeFocused()
  await expect(sidebar.getByRole('button', { name: 'Switch workspace, E2E Workspace' })).toBeVisible()
  await expect(sidebar.getByRole('link', { name: /Shop/ })).toBeVisible()
  await expect(page.getByRole('button', { name: /Shop/ })).toHaveCSS('color', ink)

  // Hold the pre-install response until the new registry and preview host are ready.
  const componentRoute = '**/api/v1/workspaces/*/sites/*/components'
  let releaseInitial!: () => void
  const previewReady = new Promise<void>(resolve => { releaseInitial = resolve })
  let captured!: () => void
  const initialCheck = new Promise<void>(resolve => { captured = resolve })
  await page.route(componentRoute, async route => {
    const response = await route.fetch()
    expect((await response.json()).data.status).toBe('missing')
    captured()
    await previewReady
    await route.fulfill({ response })
  }, { times: 1 })
  await page.getByRole('button', { name: /Shop/ }).click()

  await expect(page.getByRole('heading', { name: 'Run locally' })).toBeVisible()
  await initialCheck
  const install = page.getByRole('button', { name: 'Run install' })
  const start = page.getByRole('button', { name: 'Start dev server' })
  const openSite = page.getByRole('link', { name: 'Open site', exact: true })
  const openBuilder = page.getByRole('link', { name: 'Open Content Builder', exact: true })
  await expect(start).toBeDisabled()
  await expect(openSite).toHaveCount(0)
  await expect(openBuilder).toHaveCount(0)
  await page.evaluate(() => document.fonts.ready)
  for (const width of [1440, 1280, 1181, 980, 768, 390, 320]) {
    await page.setViewportSize({ width, height: 900 })
    for (const action of [install, start]) {
      const fits = await action.evaluate(button => {
        const label = document.createRange()
        label.selectNodeContents(button)
        const rect = button.getBoundingClientRect()
        return label.getClientRects().length === 1 && button.scrollWidth <= button.clientWidth &&
          rect.height >= 44 && rect.left >= 0 && rect.right <= innerWidth
      })
      expect(fits, `${await action.innerText()} at ${width}px`).toBe(true)
    }
    expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(width)
  }
  await page.setViewportSize({ width: 1280, height: 900 })
  await install.click()
  await expect(start).toBeEnabled()
  await expect(openSite).toHaveCount(0)
  await start.click()
  await expect(page.getByRole('heading', { name: 'Create and preview' })).toBeVisible()
  await expect(openSite).toHaveAttribute('href', 'http://127.0.0.1:4310/')
  await expect(openBuilder).toHaveAttribute('href', 'http://127.0.0.1:4310/login')
  await page.context().route('http://127.0.0.1:4310/', route => route.fulfill({ contentType: 'text/html', body: '<h1>Home</h1>' }))
  const siteOpened = page.context().waitForEvent('page')
  await openSite.press('Enter')
  const homepage = await siteOpened
  await expect(homepage).toHaveURL('http://127.0.0.1:4310/')
  await expect(homepage.getByRole('heading', { name: 'Home' })).toBeVisible()
  expect(await homepage.evaluate(() => window.opener === null)).toBe(true)
  await homepage.close()
  await expect(page).toHaveURL(/\/getting-started$/)

  await expect(page.getByLabel('Preview an existing component')).toBeVisible()
  await page.getByLabel('Preview an existing component').selectOption({ label: 'Parallax' })
  await page.getByRole('button', { name: 'Use this component' }).click()
  await page.getByRole('button', { name: 'Start preview host' }).click()
  const openPreview = page.getByRole('button', { name: 'Open fullscreen preview' })
  await expect(openPreview).toBeEnabled()
  const lateRead = page.waitForResponse(componentRoute)
  releaseInitial()
  await lateRead
  await expect(openPreview).toBeEnabled()
  await openPreview.click()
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
  await expect(openSite).toBeVisible()
  // A failed read must never trigger select_site. That transition clears
  // the saved component, its confirmed preview and any active job.
  const savedProgress = async () => (await (await page.request.get('/api/v1/onboarding')).json()).data
  const tracked = await page.request.patch('/api/v1/onboarding', {
    headers: { Origin: new URL(page.url()).origin }, data: { action: 'track_job', resourceId: 'registry-refresh' },
  })
  expect(tracked.ok()).toBe(true)
  let refreshing = true
  await page.route('**/api/v1/jobs/registry-refresh', route => route.fulfill({
    json: { data: { id: 'registry-refresh', type: 'component-registry.rebuild', status: refreshing ? 'running' : 'cancelled', events: [] } },
  }))
  const progress = await savedProgress()
  expect(progress.componentId).toBe('hero')
  expect(progress.previewConfirmedAt).toBeTruthy()
  expect(progress.activeJobId).toBe('registry-refresh')
  await page.route(componentRoute, route => route.fulfill({
    status: 503, json: { error: { code: 'unavailable', message: 'Registry temporarily unavailable' } },
  }))
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Create and preview' })).toBeVisible()
  expect(await savedProgress()).toEqual(progress)
  await expect(page.locator('.activity-card')).toContainText('Rebuild component registry')
  const retryComponents = page.getByRole('button', { name: 'Retry component check' })
  const failedRead = page.waitForResponse(componentRoute)
  await retryComponents.click()
  expect((await failedRead).status()).toBe(503)
  await expect(retryComponents).toBeEnabled()
  expect(await savedProgress()).toEqual(progress)
  await page.unroute(componentRoute)
  await retryComponents.click()
  await expect(page.getByRole('heading', { name: 'Place and verify' })).toBeVisible()
  expect(await savedProgress()).toEqual(progress)
  refreshing = false
  await expect.poll(async () => (await savedProgress()).activeJobId).toBeFalsy()
  await page.context().route('http://127.0.0.1:4310/login', route => route.fulfill({ status: 200, contentType: 'text/html', body: '<title>Editor sign-in</title>' }))
  const builderOpened = page.waitForEvent('popup')
  await page.getByRole('button', { name: 'Open Content Builder' }).click()
  const builder = await builderOpened
  await expect(builder).toHaveURL(/127\.0\.0\.1:4310\/login$/)
  await builder.close()
  await page.getByLabel(/I saved the homepage/).check()
  await page.getByRole('button', { name: 'Complete getting started' }).click()
  await expect(page.getByText('Your first website is running.')).toBeVisible()

  await page.getByRole('link', { name: 'Open site workbench' }).click()
  await expect(page).toHaveURL(/\/sites\/shop$/)
  await expect(openBuilder).toHaveAttribute('href', 'http://127.0.0.1:4310/login')
  await expect(openSite).toHaveAttribute('href', 'http://127.0.0.1:4310/')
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

  for (const status of ['invalid', 'stale', 'missing', 'ready']) {
    await page.route(componentRoute, route => route.fulfill({
      json: { data: { status, components: [], canRebuild: true } },
    }))
    await page.reload()
    await expect(page.getByRole('button', { name: 'Continue to site' })).toBeVisible()
    if (status === 'ready') expect((await savedProgress()).componentId).toBeFalsy()
    else expect((await savedProgress()).componentId).toBe('hero')
    await page.unroute(componentRoute)
  }
  await page.getByRole('button', { name: 'Continue to site' }).click()
  await expect(page).toHaveURL(/\/sites\/shop$/)
  expect((await (await page.request.get('/api/v1/onboarding')).json()).data.status).toBe('paused')
})
