// Called only after the disposable CouchDB marker and browser fixture have passed.
import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { readFileSync, readdirSync, mkdirSync, statSync, writeFileSync } from 'node:fs'
import { join } from 'node:path'
import { environment } from './launcher.mjs'

const read = file => readFileSync(file, 'utf8')

function projectFiles(path, version, legacy = false) {
  const files = {}
  function visit(relative) {
    for (const entry of readdirSync(join(path, relative), { withFileTypes: true })) {
      if (entry.name === '.git') continue
      const file = join(relative, entry.name)
      if (entry.isDirectory()) {
        visit(file)
        continue
      }
      const target = join(path, file)
      let content = read(target)
      // The three fresh dotenv entries come from a Go map, in arbitrary order.
      if (entry.name === '.env') content = content.split('\n').sort().join('\n')
      if (['couchfusion.json', 'module_setup.json'].includes(entry.name)) {
        const { cliVersion, generatedAt, ...metadata } = JSON.parse(content)
        assert.equal(cliVersion, version)
        assert(Number.isFinite(Date.parse(generatedAt)))
        if (entry.name === 'couchfusion.json') {
          // This fixture never changes the default. The older launcher
          // selected Bun implicitly and the new one records it explicitly.
          assert.equal(metadata.runtime, legacy ? undefined : 'bun')
          delete metadata.runtime
        }
        content = JSON.stringify(metadata)
      }
      files[file] = { content, mode: statSync(target).mode & 0o777 }
    }
  }
  visit('')
  return files
}

// Don't include raw file contents or command output in test failure reports.
function compare(left, right) {
  assert.deepEqual(Object.keys(left).sort(), Object.keys(right).sort())
  for (const key of Object.keys(left)) {
    assert(JSON.stringify(left[key]) === JSON.stringify(right[key]), 'Difference in ' + key)
  }
}

export function checkLegacy({ home, site, baseline, binary, version, auth, clean }) {
  const config = JSON.parse(read(join(home, '.couchfusion/config.yaml')))
  const order = JSON.parse(read(join(site, 'couchfusion.json'))).modules.join(',')
  const webFiles = projectFiles(site, version)
  function exercise(executable, label) {
    const privateHome = join(home, label)
    const root = join(privateHome, 'Test workspace')
    const settings = join(privateHome, '.couchfusion')
    mkdirSync(settings, { recursive: true })
    writeFileSync(join(settings, 'config.yaml'), JSON.stringify({ ...config, workspace: { defaultRoot: root } }))
    const env = { ...environment(privateHome), COUCHDB_ADMIN_AUTH: auth }
    for (const tool of ['git', 'bun']) {
      assert.equal(spawnSync(tool, ['--version'], { cwd: privateHome, env }).status, 0)
    }
    const logs = {}
    function run(cwd, args) {
      const result = spawnSync(executable, args, { cwd, env, input: '', encoding: 'utf8', timeout: 30_000 })
      assert.equal(result.status, 0, label + ' ' + args[0] + ' failed')
      clean(result.stdout)
      clean(result.stderr)
      assert(!result.stderr.includes('deprecated'))
      return [result.stdout, result.stderr]
    }
    const actual = run(privateHome, ['--version'])[0].trim()
    for (const args of [
      ['init', '--path', root, '--yes'],
      ['new', '--name', 'studio', '--modules', order, '--db-login-prefix', 'ac', '-y'],
      ['create_layer', '--name', 'reports', '--yes'],
    ]) {
      const cwd = args[0] === 'init' ? privateHome : root
      const output = run(cwd, args)
      logs[args[0]] = output.map(value => value.replaceAll(privateHome, 'HOME')
        .replaceAll(actual + ' | ', 'VERSION | ').replaceAll(/\d{4}\/\d\d\/\d\d \d\d:\d\d:\d\d/g, 'TIME'))
    }
    assert.equal(read(join(root, 'layers/reports/README.md')), 'Local layer starter\n')
    const legacy = label === 'previous'
    compare(webFiles, projectFiles(join(root, 'apps/studio'), actual, legacy))
    return { ...logs, ...projectFiles(root, actual, legacy) }
  }
  compare(exercise(baseline, 'previous'), exercise(binary, 'candidate'))
  console.log('PASS init, new, create_layer output and generated files, including web and CLI site parity')
}
