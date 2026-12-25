// Run from the repository root with a packaged, unpublished RC and matching-OS
// pre-switch binary. Downloads are intercepted. Only real launchers are executed.
import assert from 'node:assert/strict'
import { execFileSync, spawnSync } from 'node:child_process'
import { createHash, randomBytes } from 'node:crypto'
import { copyFileSync, existsSync, mkdirSync, mkdtempSync, readFileSync, rmSync, statSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { delimiter, join, resolve } from 'node:path'
import { expect } from '@playwright/test'
import { browser, environment, launch } from './launcher.mjs'

const [label, previous, mode] = process.argv.slice(2)
assert(/^v\d+\.\d+\.\d+-rc\.\d+$/.test(label) && previous, 'Expected vX.Y.Z-rc.N and a pre-switch binary')
const windows = process.platform === 'win32' || mode === 'windows-archive'
const arch = mode === 'linux-amd64' || windows || process.arch === 'x64' ? 'amd64' : 'arm64'
const system = windows ? 'windows' : process.platform
const binary = windows ? 'couchfusion.exe' : 'couchfusion'
const file = 'couchfusion_' + system + '_' + arch + (windows ? '.zip' : '.tar.gz')
const dist = resolve('dist')
assert(existsSync(join(dist, file)))
const scratch = mkdtempSync(join(tmpdir(), 'cf install test '))
const tools = join(scratch, 'tools')
const stable = join(scratch, 'stable')
const powershell = process.env.CF_TEST_POWERSHELL || 'powershell.exe'
const baseline = resolve(previous)
const digest = path => createHash('sha256').update(readFileSync(path)).digest('hex')
const installed = home => join(home, '.couchfusion', 'bin', binary)
const text = path => readFileSync(path, 'utf8')
const write = (path, body) => writeFileSync(path, body, { mode: 0o600 })

function install(home, tag, { latest = '0.6.0', files = tag ? dist : stable, reject = false, badHash = false } = {}) {
  const env = {
    ...environment(home), COUCHFUSION_VERSION: tag, CF_TEST_DIST: files, CF_TEST_FILE: file, CF_TEST_LATEST: latest,
    CF_TEST_BAD_HASH: badHash ? '1' : '', PATH: tools + delimiter + process.env.PATH,
    SHELL: '/bin/bash', COUCHFUSION_SKIP_PATH: windows ? '1' : '',
    POWERSHELL_TELEMETRY_OPTOUT: '1',
  }
  if (windows) env.PROCESSOR_ARCHITECTURE = mode === 'windows-archive' ? 'AMD64' : process.env.PROCESSOR_ARCHITECTURE
  const [cmd, ...args] = windows
    ? [powershell, '-NoLogo', '-NonInteractive', '-NoProfile',
        '-ExecutionPolicy', 'Bypass', '-File', resolve('scripts/release/mock-download.ps1')]
    : ['bash', resolve('scripts/install.sh')]
  const result = spawnSync(cmd, args, { cwd: home, env, encoding: 'utf8', timeout: 40_000 })
  if (result.error) throw result.error
  if (reject) {
    assert(result.status !== null && result.status !== 0, 'Installer accepted invalid release ' + (tag || latest))
    return
  }
  assert.equal(result.status, 0, 'Installer failed: ' + result.stderr.slice(0, 400))
  assert(existsSync(installed(home)))
}

function saveMockTools() {
  mkdirSync(tools)
  if (mode === 'linux-amd64') {
    // Requires an x86-64 binfmt interpreter inside the isolated Linux ARM VM.
    writeFileSync(join(tools, 'uname'), '#!/bin/sh\ncase "$1" in -m) echo x86_64;; *) /usr/bin/uname "$@";; esac\n', { mode: 0o755 })
  }
  writeFileSync(join(tools, 'curl'), `#!/bin/sh
set -eu
release="https://github.com/kangu/CouchFusion/releases"
prefix="$release/download/\${COUCHFUSION_VERSION:-$CF_TEST_LATEST}/"
case "$2" in
  "$release/latest")
    [ -z "$COUCHFUSION_VERSION" ] || exit 89
    echo "$release/tag/$CF_TEST_LATEST";;
  "$prefix$CF_TEST_FILE") cp "$CF_TEST_DIST/$CF_TEST_FILE" "$4";;
  "$prefix"SHA256SUMS)
    if [ -n "$CF_TEST_BAD_HASH" ]; then printf '%064d  %s\\n' 0 "$CF_TEST_FILE" > "$4"; else cp "$CF_TEST_DIST/SHA256SUMS" "$4"; fi;;
  *) exit 88;;
esac
`, { mode: 0o755 })
}

function packStable(home) {
  const archive = join(stable, file)
  if (windows) {
    execFileSync(powershell, ['-NoLogo', '-NoProfile', '-NonInteractive', '-Command',
      'Compress-Archive -LiteralPath couchfusion.exe -DestinationPath couchfusion_windows_amd64.zip -Force'],
      { cwd: stable, env: environment(home) })
  } else {
    execFileSync('tar', ['-czf', archive, '-C', stable, binary])
  }
  write(join(stable, 'SHA256SUMS'), digest(archive) + '  ' + file + '\n')
}

function checkLatest(home) {
  // Change the release behind Latest without changing the installer or pinning a version.
  const latest = 'v1.2.3'
  write(join(stable, binary), 'CouchFusion[v1.2.3]')
  packStable(home)
  install(home, '', { latest })
  assert.equal(text(installed(home)), 'CouchFusion[v1.2.3]')
  const before = digest(installed(home))
  for (const options of [{ latest, badHash: true }, { latest: 'v1.2.4' }, { latest: label, files: dist }]) {
    install(home, '', { ...options, reject: true })
    assert.equal(digest(installed(home)), before, 'A failed automatic update replaced the launcher')
  }
  for (const asset of ['SHA256SUMS', file]) {
    const path = join(stable, asset)
    const saved = readFileSync(path)
    rmSync(path)
    install(home, '', { latest, reject: true })
    assert.equal(digest(installed(home)), before, 'A missing ' + asset + ' changed the launcher')
    write(path, saved)
  }
  console.log('PASS automatic stable release selection, checksum, version and prerelease checks')
}

function checkRejected(home) {
  const before = digest(installed(home))
  for (const [tag, badHash] of [[label, true], [label + '1', false]]) {
    install(home, tag, { badHash, reject: true })
    assert.equal(digest(installed(home)), before, 'A failed install changed the existing binary')
  }
}

async function run() {
  saveMockTools()
  const fresh = join(scratch, 'fresh')
  const home = join(scratch, 'existing')
  mkdirSync(fresh)
  mkdirSync(home)
  install(fresh, label)
  const expectedBinary = digest(installed(fresh))
  const target = installed(home)
  mkdirSync(stable)
  const profile = join(home, system === 'darwin' ? '.bash_profile' : '.bashrc')
  if (!windows) write(profile, 'export PREVIOUS_SETTING=preserved') // No trailing newline.
  checkLatest(home)
  const updatedProfile = windows ? '' : text(profile)
  copyFileSync(baseline, join(stable, binary))
  packStable(home)
  rmSync(join(stable, 'SHA256SUMS')) // Legacy, unprefixed release.
  install(home, '')
  assert.equal(digest(target), digest(baseline), 'Default discovery did not install the stable fixture')
  if (!windows) {
    assert.equal(text(profile), updatedProfile, 'Repeated installation changed the profile')
    const shell = execFileSync('bash', ['-c', 'source "$1"; echo "$PREVIOUS_SETTING"; command -v couchfusion', 'bash', profile],
      { env: environment(home), encoding: 'utf8' })
    assert.equal(shell, 'preserved\n' + target + '\n')
  }
  checkRejected(home)
  if (mode === 'windows-archive') {
    install(home, label)
    assert.equal(digest(target), expectedBinary)
    console.log('PASS PowerShell ZIP, checksum, version, fresh install and upgrade. No Windows execution.')
    return
  }

  const root = join(home, 'Test workspace')
  const site = join(root, 'apps/studio')
  const settings = join(home, '.couchfusion')
  const passwordFile = process.env.CF_TEST_COUCHDB_PASSWORD_FILE
  const auth = Buffer.from('admin:' + (passwordFile ? text(passwordFile).trim() : randomBytes(24).toString('hex'))).toString('base64')
  async function checkLogin(value) {
    if (!passwordFile) return
    const response = await fetch('http://127.0.0.1:5984/couchfusion_release_fixture', {
      headers: { Authorization: 'Basic ' + value }, redirect: 'error', signal: AbortSignal.timeout(5000),
    })
    assert(response.ok && (await response.json()).db_name === 'couchfusion_release_fixture', 'Expected the disposable database')
  }
  await checkLogin(auth)
  const login = 'COUCHDB_URL=http://127.0.0.1:5984\nCOUCHDB_ADMIN_USER=admin\nCOUCHDB_ADMIN_AUTH=' + auth + '\n'
  const note = join(site, 'local change.txt')
  mkdirSync(site, { recursive: true })
  mkdirSync(join(root, 'layers'))
  write(join(settings, 'config.yaml'), 'inherits: embedded\nagent:\n  provider: "off"\n# keep this comment\n')
  write(join(settings, 'couchdb.env'), login)
  write(join(root, 'couchfusion.yaml'), 'repos:\n  new:\n    branch: staging\n    authPrompt: false\nprompts:\n  defaultLayerSelection: []\n')
  write(join(site, '.env'), login)
  write(join(site, 'nuxt.config.ts'), 'export default defineNuxtConfig({})\n')
  write(join(site, 'package.json'), '{"name":"studio","scripts":{"dev":"nuxt dev","registry:build":"node build.js"}}\n')
  write(join(site, 'couchfusion.json'), '{"appName":"studio","cliVersion":"0.5.0","modules":[]}\n')
  const persistent = [
    ...['config.yaml', 'couchdb.env', 'workspaces.json', 'onboarding.json'].map(f => join(settings, f)),
    join(root, 'couchfusion.yaml'), ...['.env', 'nuxt.config.ts', 'package.json', 'couchfusion.json'].map(f => join(site, f)),
  ]
  const snapshot = () => persistent.map(f => [digest(f), statSync(f).mode])
  let id
  const chromium = await browser()
  async function visit(profile, step) {
    const path = installed(profile)
    const env = { ...environment(profile), PATH: tools } // No Codex or Claude on PATH.
    const version = execFileSync(path, ['--version'], { env, cwd: profile, encoding: 'utf8' }).trim()
    if (step === 'old' || step === 'restored') {
      assert.equal(digest(path), digest(baseline))
    } else {
      assert.equal(version, label.slice(1))
      assert.equal(digest(path), expectedBinary)
    }
    const server = await launch(path, profile, env)
    const page = await chromium.newPage()
    page.setDefaultTimeout(15_000)
    let childPid, stream
    try {
      await page.goto(server.url)
      await expect(page.getByRole('main')).toBeVisible()
      const origin = new URL(server.url).origin
      async function api(endpoint, method = 'GET', data) {
        const response = await page.request.fetch(origin + '/api/v1/' + endpoint, { method, headers: { Origin: origin }, data })
        assert(response.ok(), step + ' ' + endpoint + ' returned ' + response.status())
        const body = await response.text()
        assert(!body.includes(auth))
        return JSON.parse(body).data
      }
      const bootstrap = await api('bootstrap')
      assert.equal(bootstrap.version, '1')
      assert.equal(bootstrap.mode, 'local')
      assert.equal(bootstrap.backend, 'go')
      assert.equal((await page.request.get(server.url, { maxRedirects: 0 })).status(), 401)
      if (step === 'fresh') {
        await expect(page.getByRole('button', { name: 'Continue with these settings' })).toBeVisible()
        assert.deepEqual(await api('workspaces'), [])
      } else {
        if (step === 'old') {
          id = (await api('workspaces/register', 'POST', { root, name: 'Retained' })).id
          await api('onboarding', 'PATCH', { action: 'review_settings' })
          await api('onboarding', 'PATCH', { action: 'select_workspace', resourceId: id })
          await api('onboarding', 'PATCH', { action: 'pause' })
        }
        const entries = await api('workspaces')
        assert.equal(entries.length, 1)
        assert.equal(entries[0].id, id)
        assert.equal(entries[0].available, true)
        const state = await api('onboarding')
        assert.equal(state.workspaceId, id)
        assert.equal(state.status, 'paused')
        const config = await api('workspaces/' + id + '/config')
        assert.equal(config.config.repos.new.branch, 'staging')
        assert.deepEqual(config.config.prompts.defaultLayerSelection, [])
        for (const path of [join(site, '.env'), join(settings, 'couchdb.env')]) {
          const value = text(path).match(/^COUCHDB_ADMIN_AUTH=(.+)$/m)?.[1]
          assert(value === auth)
          await checkLogin(value)
          if (!windows) assert.equal(statSync(path).mode & 0o077, 0)
        }
      }
      assert(!server.output().includes(auth) && !(await page.content()).includes(auth))
      if (step === 'second' && !windows) {
        // Leave the browser subscribed to a quiet site process through SIGTERM.
        // The script replaces itself, so the PID belongs to one disposable child.
        writeFileSync(join(tools, 'bun'), '#!/bin/sh\n[ "$*" = "run dev" ] || exit 1\nexec /bin/sleep 45\n', { mode: 0o755 })
        const dev = await api(`workspaces/${id}/sites/studio/processes/script:dev/start`, 'POST', {})
        assert(dev.status === 'running' && Number.isInteger(dev.pid) && dev.pid > 1)
        childPid = dev.pid
        stream = await page.evaluateHandle(async (processId) => {
          const response = await fetch('/api/v1/processes/' + encodeURIComponent(processId) + '/events', { signal: AbortSignal.timeout(20_000) })
          if (!response.ok || !response.headers.get('content-type')?.startsWith('text/event-stream')) {
            throw new Error('Could not subscribe to the site process')
          }
          const reader = response.body.getReader()
          if ((await reader.read()).done) throw new Error('Activity stream closed early')
          return reader
        }, dev.id)
        process.kill(childPid, 0)
      }
    } finally {
      try {
        await server.stop()
      } finally {
        await stream?.dispose()
        await page.close()
      }
    }
    if (childPid) {
      assert.throws(() => process.kill(childPid, 0), { code: 'ESRCH' }, 'Launcher left a managed child running')
      console.log('PASS SIGTERM with open Activity stream and live child')
    }
  }
  try {
    await visit(fresh, 'fresh')
    await visit(home, 'old')
    const before = snapshot()
    install(home, label)
    assert.deepEqual(snapshot(), before)
    await visit(home, 'upgrade')
    assert.deepEqual(snapshot(), before)
    write(note, 'Preserve this post-upgrade edit.\n')
    persistent.push(note)
    const updated = snapshot()
    await visit(home, 'second')
    assert.deepEqual(snapshot(), updated)
    copyFileSync(baseline, target)
    await visit(home, 'restored')
    assert.deepEqual(snapshot(), updated)
    console.log('PASS ' + system + '/' + arch + ' fresh install, rejected updates, upgrade, second launch and rollback with retained data')
  } finally {
    await chromium.close()
  }
}

try { await run() } finally { rmSync(scratch, { recursive: true, force: true }) }
