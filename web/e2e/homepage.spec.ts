import { expect, test } from '@playwright/test'

test('chooses a homepage once after install and opens Builder without a generation step', async ({ page }) => {
  const sitePath = '/workspaces/workspace-e2e/sites/shop'
  await page.goto('/?token=' + 'A'.repeat(43))
  await expect(page).toHaveURL(/\/getting-started$/)
  await expect(page.getByRole('heading', { name: 'Install dependencies' })).toBeVisible()
  await expect(page.getByRole('radio')).toHaveCount(0)
  await page.getByRole('button', { name: 'Run install' }).click()
  const chooser = page.getByRole('group', { name: 'Choose your starting point' })
  await expect(chooser.getByRole('radio')).toHaveCount(4)
  await expect(page.getByRole('button', { name: 'Choose a starting point' })).toBeDisabled()
  await expect(page.getByRole('button', { name: 'Start dev server' })).toHaveCount(0)

  // Both entry points reflect the same pending choice, even after a refresh.
  await page.goto(sitePath)
  await expect(chooser).toBeVisible()
  await expect(page.locator('[data-task="script:dev"]')).toBeDisabled()
  await expect(page.locator('[data-action="start-preview-host"]')).toBeDisabled()
  await expect(page.locator('[data-task="script:registry:build"]')).toBeEnabled()
  await chooser.getByRole('radio', { name: 'Empty site' }).check()
  await expect(page.getByRole('button', { name: 'Start empty' })).toBeEnabled()
  await page.goto('/getting-started')
  await expect(chooser.getByRole('radio', { checked: true })).toHaveCount(0)
  for (const [name, id] of [['Stillwater', 'stillwater'], ['Offset Studio', 'offset'], ['Forma', 'forma']] as const) {
    const phone = id === 'forma'
    if (phone) await page.setViewportSize({ width: 390, height: 844 })
    const preview = chooser.getByRole('button', { name: 'Preview ' + name })
    await preview.click()
    const dialog = page.getByRole('dialog', { name: name + ' homepage preview' })
    const image = dialog.getByRole('img', { name: name + ' full homepage' })
    await expect.poll(() => image.evaluate((img: HTMLImageElement) => img.naturalHeight > 0 && img.currentSrc))
      .toContain('/art/homepages/' + id + (phone ? '-phone' : '-page') + '.webp')
    if (phone) {
      await dialog.getByRole('button', { name: 'Select template' }).click()
    } else {
      await page.keyboard.press('Escape')
      await expect(preview).toBeFocused()
    }
    await expect(dialog).toHaveCount(0)
  }
  await expect(chooser.getByRole('radio', { name: 'Forma' })).toBeChecked()
  expect(await page.evaluate(() => document.documentElement.scrollWidth)).toBeLessThanOrEqual(390)
  const choice = page.waitForRequest('**/api/v1' + sitePath + '/homepage')
  await page.getByRole('button', { name: 'Use Forma' }).click()
  expect((await choice).postDataJSON()).toEqual({ template: 'forma' })
  await expect(page.getByRole('heading', { name: 'Run your site' })).toBeVisible()
  await page.reload()
  await expect(page.getByRole('heading', { name: 'Forma', exact: true })).toBeVisible()
  await page.getByRole('button', { name: 'Start dev server' }).click()
  await expect(page.getByRole('link', { name: 'Open Content Builder' })).toHaveAttribute('href', 'http://127.0.0.1:4310/login')
  await page.getByRole('button', { name: 'Complete getting started' }).click()
  await expect(page.getByText('You chose Forma.', { exact: false })).toBeVisible()
  const { data } = await (await page.request.get('/api/v1/onboarding')).json()
  expect(data.status).toBe('completed')
  expect(data.componentId).toBeUndefined()
  expect(data.placementConfirmedAt).toBeUndefined()
})
