import { spawnSync } from 'node:child_process'
import { existsSync, readFileSync } from 'node:fs'
import { fileURLToPath } from 'node:url'

const [command, target] = process.argv.slice(2)
if (!['public', 'admin'].includes(target)) throw new Error('Specify public or admin')
const root = new URL('../', import.meta.url)
const output = new URL(target === 'admin' ? '.output_admin/dist/' : '.output/dist/', root)
if (command !== 'build' && existsSync('.env')) process.loadEnvFile?.('.env')

if (command === 'build' || command === 'generate') {
  const cli = fileURLToPath(new URL('node_modules/nuxt/bin/nuxt.mjs', root))
  const result = spawnSync(process.execPath, [cli, command], {
    stdio: 'inherit',
    env: {
      ...process.env,
      NODE_ENV: 'production',
      COUCHFUSION_BUILD_TARGET: target,
      // Auth validates the format during Nuxt setup. Actual access is runtime-only.
      COUCHDB_ADMIN_AUTH: process.env.COUCHDB_ADMIN_AUTH || Buffer.from('build:placeholder').toString('base64'),
    },
  })
  if (result.error) throw result.error
  if (result.status !== 0) process.exit(result.status ?? 1)
} else if (command !== 'preview') {
  throw new Error('Specify build, generate or preview')
}

const manifest = new URL('route-inventory.json', output)
if (!existsSync(manifest)) throw new Error('Run build:' + target + ' first')
const inventory = JSON.parse(readFileSync(manifest, 'utf8'))
if (inventory.target !== target) throw new Error('Wrong artifact for the ' + target + ' target')
if (Boolean(inventory.static) !== (command === 'generate')) throw new Error('Run build:' + target + ' for a server artifact')
if (command === 'preview') {
  delete process.env.NITRO_UNIX_SOCKET
  process.env.NITRO_HOST = '127.0.0.1'
  await import(new URL('server/index.mjs', output).href)
}
