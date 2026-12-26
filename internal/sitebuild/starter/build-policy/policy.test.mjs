import assert from 'node:assert/strict'
import { spawnSync } from 'node:child_process'
import { copyFileSync, mkdirSync, mkdtempSync, rmSync, writeFileSync } from 'node:fs'
import { tmpdir } from 'node:os'
import { resolve } from 'node:path'
import { test } from 'node:test'
import { productionBuild } from './module.mjs'
import { publicSite } from './public.mjs'
import { selectHandlers, selectPages } from './routes.mjs'

const root = resolve('workspace', 'apps', 'example')

test('public is the default and neither target shares output or development files', t => {
  const key = 'COUCHFUSION_BUILD_TARGET'
  const original = process.env[key]
  t.after(() => {
    if (original === undefined) delete process.env[key]
    else process.env[key] = original
  })
  delete process.env[key]
  assert.equal(productionBuild().buildDir, '.nuxt-public')
  assert.equal(productionBuild().nitro.output.dir, './.output/dist')
  process.env[key] = 'admin'
  assert.equal(productionBuild().buildDir, '.nuxt-admin')
  assert.equal(productionBuild().nitro.output.dir, './.output_admin/dist')
  process.env[key] = 'other'
  assert.throws(productionBuild, /target/)
})

test('page sources, paths, child paths and aliases require individual approval', t => {
  const original = publicSite.pages
  t.after(() => { publicSite.pages = original })
  publicSite.pages = [
    ['app/pages/articles.vue', '/articles'],
    ['app/pages/articles.vue', '/news'],
    ['app/pages/story.vue', '/articles/story'],
  ]
  const file = resolve(root, 'app/pages/articles.vue')
  const other = resolve(root, 'app/pages/report.vue')
  const pages = [{
    file, path: '/articles', alias: ['/news', '/private-news'], redirect: '/private-news',
    meta: { __nuxt_dynamic_meta_key: new Set(['alias', 'path', 'redirect', 'props']) },
    children: [
      { file: resolve(root, 'app/pages/story.vue'), path: 'story', alias: 'staff' },
      { file: other, path: 'report' },
    ],
  }, { file, path: '/reports' }, { file: other, path: '/articles' }]
  const admin = []
  assert.deepEqual(selectPages(root, structuredClone(pages), false, admin), pages)
  assert.equal(admin.length, 5)
  const inventory = []
  const selected = selectPages(root, pages, true, inventory)
  assert.equal(selected.length, 1)
  assert.equal(selected[0].redirect, undefined)
  assert.deepEqual([...selected[0].meta.__nuxt_dynamic_meta_key], ['props'])
  assert.deepEqual(selected[0].alias, ['/news'])
  assert.equal(selected[0].children.length, 1)
  assert.deepEqual(inventory, [
    { source: 'app/pages/articles.vue', path: '/articles', aliases: ['/news'] },
    { source: 'app/pages/story.vue', path: '/articles/story', aliases: [] },
  ])
})

test('both scanned and registered handlers need the exact source, method and path', () => {
  const layers = resolve(root, '../../layers')
  const stats = { handler: resolve(layers, 'analytics/server/api/stats.post.ts'), route: '/api/stats', method: 'post' }
  const handlers = [
    stats,
    { ...stats, method: 'get' },
    { ...stats, middleware: true },
    { ...stats, handler: 'foo/server/api/stats.post.ts' },
    { ...stats, handler: '../../layers/analytics/server/api/stats.post.ts' },
    { ...stats, handler: resolve(root, 'server/api/stats.post.ts') },
    { ...stats, route: '/staff-stats' },
    { handler: resolve(layers, 'analytics/server/routes/a.js.ts'), route: '/a.js' },
    { handler: resolve(layers, 'content/server/api/content/pages.get.ts'), route: '/api/content/pages', method: 'get' },
  ]
  const inventory = []
  const selected = selectHandlers(root, handlers, true, inventory)
  assert.deepEqual(inventory.map(({ method, route }) => [method, route]), [
    ['post', '/api/stats'], ['get', '/a.js'], ['get', '/api/content/pages'],
  ])
  assert.equal(selected[2].handler, root + '/build-policy/public-pages.ts')
  assert.equal(handlers[7].method, undefined)
  assert.deepEqual(selectHandlers(root, handlers, false, []), handlers)
})

test('a copied server rejects the wrong inventory and keeps admin on loopback', t => {
  const dir = mkdtempSync(resolve(tmpdir(), 'couchfusion-entry-'))
  t.after(() => rmSync(dir, { recursive: true, force: true }))
  const inventory = resolve(dir, 'route-inventory.json')
  mkdirSync(resolve(dir, 'server'))
  copyFileSync(new URL('./entry.mjs', import.meta.url), resolve(dir, 'server/couchfusion.mjs'))
  // Use a stub listener so this check never connects to a database or opens a port.
  writeFileSync(resolve(dir, 'server/index.mjs'), `
    import { configureServer } from './couchfusion.mjs'
    configureServer('admin')
    console.log(JSON.stringify([process.env.NITRO_HOST, process.env.NITRO_PORT, process.env.NITRO_UNIX_SOCKET]))
  `)
  const run = () => spawnSync(process.execPath, ['server/index.mjs'], {
    cwd: dir, encoding: 'utf8',
    env: { ...process.env, NITRO_HOST: '::', NITRO_UNIX_SOCKET: '/unused', NITRO_PORT: '', PORT: '', COUCHFUSION_BUILD_TARGET: 'public' },
  })
  assert.notEqual(run().status, 0)
  for (const invalid of [{ target: 'public' }, { target: 'admin', static: true }]) {
    writeFileSync(inventory, JSON.stringify(invalid))
    const result = run()
    assert.notEqual(result.status, 0)
    assert.match(result.stderr, /does not match the compiled server/)
    assert.equal(result.stdout, '')
  }
  writeFileSync(inventory, JSON.stringify({ target: 'admin' }))
  const result = run()
  assert.equal(result.status, 0, result.stderr)
  assert.deepEqual(JSON.parse(result.stdout), ['127.0.0.1', '3001', null])
})
