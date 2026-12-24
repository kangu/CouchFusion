import { expect, test } from '@playwright/test'

test('opens the managed site, starts a slot and explicitly applies a reviewed page proposal', async ({ page }) => {
  const unexpected: string[] = []
  const applies: string[] = []
  page.on('pageerror', error => unexpected.push(error.message))
  page.on('request', request => {
    const path = new URL(request.url()).pathname
    if (/\/requests\/[^/]+\/apply$/.test(path)) applies.push(request.method())
    if (/\/(register|initialize|config|tasks|preview-host|agent-conversations|processes|dependencies|onboarding)(\/|$)/.test(path) && path.startsWith('/api/')) unexpected.push(path)
  })
  page.on('response', response => {
    const path = new URL(response.url()).pathname
    if (path.startsWith('/api/') && response.status() >= 400) unexpected.push(path + ' ' + response.status())
  })
  await page.goto(process.env.CF_TEST_LINK!)
  await expect(page.getByRole('heading', { name: 'Example workspace' })).toBeVisible()
  await expect(page.getByRole('button', { name: 'Register existing' })).toHaveCount(0)
  await page.goto('/workspaces/demo/sites/blog')
  const site = page.getByTestId('site-managed')
  await expect(site).toContainText('Hero.vue')
  await site.getByRole('link', { name: 'Open dev page' }).click()
  await page.getByRole('button', { name: 'Start', exact: true }).first().click()
  await expect(page.frameLocator('iframe[title="Site builder"]').getByRole('heading', { name: 'fake dev' })).toBeVisible()
  await page.getByRole('button', { name: 'LLM request' }).click()
  await page.getByLabel('What should change?').fill('Change the home page')
  await page.getByRole('button', { name: 'Send request' }).click()
  await expect(page.getByTestId('request-apply')).toBeEnabled({ timeout: 15_000 })
  expect(applies).toEqual([])
  await page.getByTestId('request-apply').click()
  await expect(page.getByText('Applied 1 page change(s).', { exact: false })).toBeVisible()
  expect(applies).toEqual(['POST'])
  await page.getByRole('button', { name: 'Close request drawer' }).click()
  await page.getByRole('button', { name: 'Stop', exact: true }).click()
  await expect(page.getByRole('button', { name: 'Start', exact: true }).first()).toBeVisible()
  await page.getByRole('link', { name: 'Back to blog' }).click()
  await page.getByRole('link', { name: 'System', exact: true }).click({ timeout: 5000 })
  await expect(page.getByRole('heading', { name: 'Git', exact: true })).toBeVisible()
  await expect(page.locator('.health-card')).toHaveCount(4)
  await expect(page.locator('.health-card button')).toHaveCount(0)
  await expect(page.getByRole('link', { name: 'Getting started', exact: true })).toHaveCount(0)
  expect(unexpected).toEqual([])
})
