import { expect, test } from '@playwright/test'

const launchToken = 'AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA'

test('controls an explicit CouchFusion workspace from one local UI', async ({ page }) => {
  await page.goto(`/?token=${launchToken}`)
  const title = page.getByRole('heading', { name: 'Workspaces' })
  await expect(title).toBeVisible()
  expect(await title.evaluate((element) => Number.parseFloat(getComputedStyle(element).fontSize))).toBeLessThanOrEqual(64)

  await page.setViewportSize({ width: 390, height: 844 })
  expect(await title.evaluate((element) => Number.parseFloat(getComputedStyle(element).fontSize))).toBeLessThanOrEqual(48)
  await page.setViewportSize({ width: 1280, height: 720 })

  await page.getByRole('button', { name: 'Register existing' }).click()
  await page.getByLabel('Absolute path').fill('/tmp/couchfusion-e2e-workspace')
  await page.getByLabel('Display name').fill('E2E Workspace')
  await page.getByRole('button', { name: 'Register exact path' }).click()
  await expect(page.getByRole('heading', { name: 'E2E Workspace' })).toBeVisible()

  await page.getByRole('link', { name: 'Sites', exact: true }).click()
  await page.getByRole('button', { name: 'Create site' }).click()
  await page.getByLabel('Site name').fill('catalog')
  await page.getByLabel('Database login prefix').fill('ac')
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByRole('checkbox', { name: 'content' }).check()
  await page.getByRole('button', { name: 'Continue' }).click()
  await page.getByRole('dialog').getByRole('button', { name: 'Create site' }).click()
  await expect(page.getByRole('heading', { name: 'Activity' })).toBeVisible()
  await expect(page.getByText('site.create', { exact: true })).toBeVisible()

  await page.getByRole('link', { name: 'Sites', exact: true }).click()
  await page.getByRole('link', { name: /Shop/ }).click()
  const components = page.getByRole('region', { name: 'Local content components' })
  const tasks = page.getByRole('region', { name: 'Curated tasks' })
  await expect(components).toContainText('2 components')
  await expect(components.getByText('Hero', { exact: true })).toBeVisible()
  await expect(components.getByText('app/components/content/Hero.vue')).toBeVisible()
  const desktopComponents = await components.boundingBox()
  const desktopTasks = await tasks.boundingBox()
  expect(desktopTasks?.x).toBeLessThan(desktopComponents?.x ?? 0)

  const openResponse = page.waitForResponse((response) => response.url().endsWith('/components/hero/open'))
  await components.getByRole('button', { name: 'Open source' }).first().click()
  expect((await openResponse).status()).toBe(204)

  await components.getByRole('button', { name: 'Rebuild registry' }).click()
  await expect(page.getByText('component-registry.rebuild', { exact: true })).toBeVisible()

  await page.setViewportSize({ width: 390, height: 844 })
  const mobileComponents = await components.boundingBox()
  const mobileTasks = await tasks.boundingBox()
  expect(mobileComponents?.y).toBeLessThan(mobileTasks?.y ?? 0)
  await page.setViewportSize({ width: 1280, height: 720 })

  await tasks.getByRole('button', { name: 'Run' }).first().click()
  await expect(page.getByText('succeeded', { exact: true })).toBeVisible()
  await tasks.getByRole('button', { name: 'Start' }).click()
  await expect(page.getByRole('link', { name: /127\.0\.0\.1:4310/ })).toBeVisible()
  await page.getByRole('button', { name: 'Stop' }).click()
  await expect(page.getByRole('heading', { name: 'stopped' })).toBeVisible()

  const settings = page.waitForResponse(response => response.url().endsWith('/config') && response.url().includes('/api/v1/'))
  await page.getByRole('link', { name: 'Configuration' }).click()
  const { data: { revision } } = await (await settings).json()
  expect(revision).toMatch(/^[a-f0-9]{64}$/)
  await page.getByLabel(/Default project root/).fill('/tmp/unsaved edit')
  await page.getByRole('button', { name: 'Review changes' }).click()
  await page.route('**/api/v1/workspaces/*/config', route => route.fulfill({
    status: 409,
    json: { error: { code: 'conflict', message: 'Configuration changed since you opened it.' } },
  }), { times: 1 })
  const firstSave = page.waitForRequest(request => request.method() === 'PUT' && request.url().endsWith('/config'))
  await page.getByRole('button', { name: 'Save override' }).click()
  expect((await firstSave).postDataJSON()).toEqual({ revision, workspace: { defaultRoot: '/tmp/unsaved edit' } })
  await expect(page.getByRole('alert')).toContainText('Configuration changed')
  await expect(page.getByText('/tmp/unsaved edit', { exact: true })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Save override' })).toBeDisabled()
  await page.getByRole('button', { name: 'Reload configuration' }).click()
  await expect(page.getByLabel(/Default project root/)).toHaveValue('/tmp/couchfusion-e2e-workspace/apps')
  await page.getByLabel(/Default project root/).fill('/tmp/couchfusion-e2e-workspace/new apps')
  await page.getByRole('button', { name: 'Review changes' }).click()
  await page.getByRole('button', { name: 'Save override' }).click()
  await expect(page.getByRole('status')).toContainText('saved')
  await expect(page.getByRole('alert')).toHaveCount(0)
  await expect(page.getByLabel(/Default project root/)).toHaveValue('/tmp/couchfusion-e2e-workspace/new apps')

  await page.getByRole('link', { name: 'Workspaces' }).click()
  await page.getByRole('button', { name: 'Forget' }).click()
  await expect(page.getByText('Files at')).toBeVisible()
  await page.getByRole('button', { name: 'Forget registration' }).click()
  await expect(page.getByRole('heading', { name: 'Connect the first workspace.' })).toBeVisible()
})
