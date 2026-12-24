// Requires a disposable CouchDB with the marker database and a private
// password file. No HTTP mocking, shell prompts, provider account or public clone.
import { execFileSync } from 'node:child_process'
import { randomBytes } from 'node:crypto'
import { existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { join, resolve } from 'node:path'
import assert from 'node:assert/strict'
import { expect } from '@playwright/test'
import { browser, environment, launch } from './launcher.mjs'
import { checkLegacy } from './legacy.mjs'

const passwordFile = process.env.CF_TEST_COUCHDB_PASSWORD_FILE
assert(process.argv[2] && passwordFile, 'Supply a launcher path and CF_TEST_COUCHDB_PASSWORD_FILE')
const binary = resolve(process.argv[2])
const password = readFileSync(passwordFile, 'utf8').trim()
assert(password.length > 0)
const auth = Buffer.from('admin:' + password).toString('base64')
const marker = await fetch('http://127.0.0.1:5984/couchfusion_release_fixture', {
  headers: { Authorization: 'Basic ' + auth }, redirect: 'error', signal: AbortSignal.timeout(5000),
})
assert(marker.ok && (await marker.json()).db_name === 'couchfusion_release_fixture', 'Missing disposable database marker')
const home = mkdtempSync(join(tmpdir(), 'couchfusion-fresh-'))
const settings = join(home, '.couchfusion')
const root = join(home, 'Test workspace')
const site = join(root, 'apps', 'studio')
const env = environment(home)
const text = path => readFileSync(path, 'utf8')
const json = path => JSON.parse(text(path))
const branch = 'test/rc'
function starter(name, files) {
  const cwd = join(home, name)
  mkdirSync(cwd)
  const git = (...args) => execFileSync('git', args, { cwd, env, stdio: 'pipe' })
  git('init', '-b', branch)
  for (const [file, contents] of Object.entries(files)) {
    const path = join(cwd, file)
    mkdirSync(join(path, '..'), { recursive: true })
    writeFileSync(path, contents)
  }
  git('add', '.')
  git('-c', 'user.name=Release Test', '-c', 'user.email=release@example.invalid', 'commit', '-m', 'Local starter')
  return cwd
}

let chromium, server
try {
  const layers = starter('layers', { 'auth/package.json': '{}', 'content/package.json': '{}' })
  const app = starter('app', {
    '.gitignore': '.env\n',
    'package.json': JSON.stringify({ name: 'studio', dependencies: {}, scripts: { dev: 'node dev.js', 'registry:build': 'node registry.js' } }),
    'nuxt.config.ts': "export default defineNuxtConfig({ extends: [], runtimeConfig: { dbLoginPrefix: 'ns-' } })\n",
  })
  const layer = starter('layer', { 'README.md': 'Local layer starter\n' })
  mkdirSync(settings)
  writeFileSync(join(settings, 'config.yaml'), JSON.stringify({
    agent: { provider: 'off' },
    inherits: 'embedded',
    repos: { init: { url: layers, branch }, new: { url: app, branch }, create_layer: { url: layer, branch } },
    workspace: { defaultRoot: root }, prompts: { defaultLayerSelection: [] },
  }))
  const version = execFileSync(binary, ['--version'], { cwd: home, env, encoding: 'utf8' }).trim()
  chromium = await browser()
  server = await launch(binary, home)
  const page = await chromium.newPage({ viewport: { width: 1280, height: 720 } })
  page.setDefaultTimeout(10_000)
  const button = name => page.getByRole('button', { name, exact: true })
  const heading = name => page.getByRole('heading', { name, exact: true })
  const editorName = 'writer-' + randomBytes(8).toString('hex')
  const editorPassword = randomBytes(18).toString('base64url')
  const secrets = [password, auth, editorPassword]
  const clean = value => assert(!secrets.some(secret => value.includes(secret)), 'A private login escaped the site environment')
  let created = 0
  const responses = []
  page.on('response', response => {
    const { pathname } = new URL(response.url())
    if (pathname.startsWith('/api/v1/') && !response.headers()['content-type']?.includes('text/event-stream')) {
      responses.push(response.text().catch(() => ''))
    }
    if (pathname.endsWith('/sites') && response.request().method() === 'POST') created++
  })
  await page.goto(server.url)
  await button('Continue with these settings').click()
  await expect(heading('Connect workspace')).toBeVisible()
  await expect(page.getByLabel('Absolute path')).toHaveValue(root)
  await button('Review').click()
  await button('Initialize now').click()
  const registered = page.locator('.selection-list button').filter({ hasText: root })
  await registered.click()
  await expect(heading('Create or select site')).toBeVisible()
  await expect(page.getByText('Select the workspace to continue.', { exact: true })).toHaveCount(0)
  await page.getByLabel('Site name').fill('studio')
  await page.getByLabel('Database login prefix').fill('ac')
  await expect(page.getByLabel('Starter branch')).toHaveValue(branch)
  await button('Continue').click()
  await button('Continue').click()
  await page.getByRole('radio', { name: 'Configure later' }).check()
  await button('Continue').click()
  await button('Create site').click()
  await expect(page.getByRole('alert').filter({ hasText: 'No site was cloned' })).toBeVisible()
  assert(!existsSync(site), 'Failed Auth must leave no site directory')
  await button('Back').click()
  await button('Back').click()
  await page.getByLabel('Enter credentials for this site').check()
  await page.getByLabel('Admin username').fill('admin')
  await page.getByLabel('Admin password').fill(password)
  await button('Continue').click()
  await page.getByRole('radio', { name: 'Create a new editor' }).check()
  await page.getByLabel('Editor username').fill(editorName)
  await page.getByLabel('Editor password', { exact: true }).fill(editorPassword)
  await page.getByLabel('Confirm editor password').fill(editorPassword)
  await button('Continue').click()
  clean(await page.content())
  await button('Create site').click()
  await expect(heading('Run locally')).toBeVisible({ timeout: 15_000 })
  await page.reload()
  await expect(heading('Run locally')).toBeVisible()
  await page.goto(new URL('/activity', server.url).href)
  await page.reload()
  await expect(page.locator('.activity-card')).toHaveCount(3)
  await expect(page.locator('.activity-card').first()).toContainText('studio')
  await expect(page.locator('.activity-card').first()).toContainText('Completed')
  await expect(page.locator('.activity-card').nth(1)).toContainText('No site was cloned')
  await expect(page.locator('.activity-card').last()).toContainText(root)
  assert.equal(created, 2, 'Reload must not resubmit the job')
  const metadata = json(join(site, 'couchfusion.json'))
  assert.equal(metadata.runtime, 'bun')
  const setup = json(join(site, 'docs/module_setup.json'))
  for (const data of [metadata, setup]) assert.equal(data.cliVersion, version)
  assert.deepEqual(metadata.modules.sort(), ['auth', 'content'])
  assert.deepEqual(setup.selectedModules.sort(), ['auth', 'content'])
  const config = text(join(site, 'nuxt.config.ts'))
  assert.match(config, /dbLoginPrefix: 'ac-'/)
  for (const module of ['auth', 'content']) {
    assert.equal(json(join(site, 'package.json')).dependencies['@my/' + module], 'file:../../layers/' + module)
    assert(config.includes('../../layers/' + module))
  }
  const dotenv = join(site, '.env')
  assert.equal(statSync(dotenv).mode & 0o077, 0)
  assert(text(dotenv).includes('COUCHDB_ADMIN_AUTH=' + auth))
  assert(!text(dotenv).includes(editorPassword))
  const login = await fetch('http://127.0.0.1:5984/_session', {
    method: 'POST', headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify({ name: 'ac-' + editorName, password: editorPassword }), redirect: 'error',
  })
  assert(login.ok, 'The newly created editor cannot sign in')
  assert.deepEqual((await login.json()).roles, ['editor'])
  const cookie = text(dotenv).match(/^COUCHDB_COOKIE_SECRET=(.+)$/m)
  assert(cookie, 'Missing CouchDB cookie secret')
  secrets.push(cookie[1])
  const { workspaceId, siteId } = json(join(settings, 'onboarding.json'))
  await page.goto(new URL(`/workspaces/${workspaceId}/sites/${siteId}`, server.url).href)
  await button('Set up editor').click()
  const dialog = page.getByRole('dialog', { name: 'Set up editor' })
  await expect(dialog).toBeVisible()
  await page.evaluate(() => document.fonts.ready)
  await expect(button('Create editor')).toBeInViewport({ ratio: 1 })
  assert.equal(await dialog.evaluate(el => el.scrollHeight - el.clientHeight), 0, 'Editor setup should fit at 1280 × 720')
  await dialog.getByLabel('Editor username').fill(editorName)
  await dialog.getByLabel('Editor password', { exact: true }).fill(editorPassword + '-replacement')
  await dialog.getByLabel('Confirm editor password').fill(editorPassword + '-replacement')
  await expect(button('Create editor')).toBeDisabled()
  await dialog.getByRole('checkbox').check()
  await button('Create editor').click()
  await expect(dialog.getByRole('alert')).toContainText('username is taken')
  await expect(dialog.getByLabel('Editor password', { exact: true })).toHaveValue('')
  await dialog.getByRole('radio', { name: 'Use an existing account' }).check()
  await dialog.getByLabel('Editor username').fill(editorName)
  await dialog.getByLabel('Editor password', { exact: true }).fill(editorPassword)
  await button('Verify account').click()
  await expect(page.getByText('Editor sign-in verified.', { exact: true })).toBeVisible()
  clean(await page.content())
  assert(!existsSync(join(settings, 'couchdb.env')), 'One-site login leaked into global settings')
  for (const file of ['workspaces.json', 'onboarding.json', 'config.yaml']) clean(text(join(settings, file)))
  clean(await page.evaluate(() => JSON.stringify([localStorage, sessionStorage, location.href])))
  clean(server.output())
  for (const result of await Promise.all(responses)) clean(result)
  console.log('PASS fresh Content + Auth, editor-only login, duplicate protection, deferred verification, missing admin login, explicit retry, reload, private credentials, version ' + version)
  if (process.argv[3]) checkLegacy({ home, site, baseline: resolve(process.argv[3]), binary, version, auth, clean })
} finally {
  try {
    await chromium?.close()
  } finally {
    try { await server?.stop() } finally { rmSync(home, { recursive: true, force: true }) }
  }
}
