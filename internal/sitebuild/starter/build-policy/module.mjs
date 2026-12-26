import { readFile, readdir, writeFile } from 'node:fs/promises'
import { resolve } from 'node:path'
import { publicSite } from './public.mjs'
import { selectHandlers, selectPages, source } from './routes.mjs'

/** Only load the policy for production. Development keeps the full workspace. */
export function productionBuild() {
  const target = process.env.COUCHFUSION_BUILD_TARGET || 'public'
  if (target !== 'public' && target !== 'admin') throw new Error('Expected a public or admin build target')
  const dir = target === 'admin' ? './.output_admin/dist' : './.output/dist'
  return {
    buildDir: '.nuxt-' + target,
    devtools: { enabled: false },
    sourcemap: false,
    // Keep prerendered payloads inline, including the root "/" page.
    experimental: { scanPageMeta: 'after-resolve', payloadExtraction: false },
    modules: [(_, nuxt) => install(nuxt, target)],
    nitro: {
      preset: 'node-server',
      output: { dir, publicDir: dir + '/public', serverDir: dir + '/server' },
    },
  }
}

/** Install after modules have registered layer pages, middleware and Nitro configuration. */
function install(nuxt, target) {
  const isPublic = target === 'public'
  const { rootDir: root, buildDir } = nuxt.options
  const inventory = { target, pages: null, handlers: null }
  nuxt.hook('modules:done', () => {
    if (isPublic) {
      stripEditorConfig(nuxt.options)
      nuxt.hook('vite:extendConfig', (config, { isClient }) => {
        config.plugins.push(visitorCode(root, isClient))
      })
    }
    // Nuxt resolves page metadata and calls pages:resolved during app:templates.
    // Work on the final tree, before routes.mjs and the plugin lists are emitted.
    nuxt.hook('app:templates', app => {
      const pages = []
      app.pages = selectPages(root, app.pages, isPublic, pages)
      inventory.pages = pages
      if (isPublic) {
        const keep = (file, approved) => {
          const path = source(root, file)
          return approved.includes(path) || /^node_modules\/(nuxt|@pinia\/nuxt)\/dist\//.test(path) ||
            source(buildDir, file) === 'components.plugin.mjs'
        }
        app.plugins = app.plugins.filter(plugin => keep(plugin.src, publicSite.plugins))
        app.middleware = app.middleware.filter(item => keep(item.path, publicSite.middleware))
        for (const [name, layout] of Object.entries(app.layouts)) {
          if (!publicSite.layouts.includes(source(root, layout.file))) delete app.layouts[name]
        }
      }
    })
    nuxt.hook('nitro:config', config => {
      // Read credentials from the deployment environment, never from a build machine.
      const runtime = config.runtimeConfig
      if ('couchUrl' in runtime) runtime.couchUrl = 'http://localhost:5984'
      for (const key of ['couchAdminAuth', 'nostrSenderNsec']) {
        if (key in runtime) runtime[key] = ''
      }
      if (runtime.imagekit) runtime.imagekit.privateKey = ''
      if (runtime.proofOfWork) runtime.proofOfWork.secret = ''
      if (!isPublic) {
        // Database also comes with Analytics and Content. Its sync handlers
        // still need the session check when the site omits the login UI.
        if (!nuxt.options.alias['#auth']) {
          config.alias ??= {}
          config.alias['#auth/server/utils/assert-admin-session'] = resolve(root, '../../layers/auth/server/utils/assert-admin-session.ts')
        }
        return
      }
      stripEditorConfig(config)
      config.experimental = { ...config.experimental, websocket: false, tasks: false }
      config.routeRules = { '/__nuxt_error': { cache: false } }
      config.publicAssets = config.publicAssets.filter(asset =>
        (source(root, asset.dir) === 'public' && !asset.baseURL) ||
        ['manifest', 'manifest/meta', 'dist/client/_nuxt'].includes(source(buildDir, asset.dir)))
    })
    nuxt.hook('nitro:build:before', server => {
      if (!isPublic) return
      // Nuxt computes prerender candidates from the unfiltered pages:extend
      // tree. Only static generation needs a starting page.
      server.options.prerender.routes = server.options.static ? ['/', '/200.html', '/404.html'] : []
    })
    nuxt.hook('nitro:init', nitro => {
      const attach = instance => {
        instance.hooks.hook('rollup:before', (server, rollup) => {
          // Nitro 2 rescans the filesystem AFTER rollup:before. Filter at the
          // start of Rollup, before its virtual handlers and plugins are read.
          rollup.plugins.unshift({
            name: 'couchfusion-build-policy',
            buildStart() {
              const { options } = server
              const handlers = [...server.scannedHandlers, ...options.handlers]
              const accepted = []
              if (isPublic) {
                options.plugins = options.plugins.filter(file => publicSite.serverPlugins.includes(source(root, file)))
                server.scannedHandlers = []
                options.handlers = [
                  { middleware: true, handler: resolve(root, 'build-policy/public-boundary.ts') },
                  ...handlers.filter(h => h.route === '/__nuxt_error' && h.handler === options.renderer),
                  ...selectHandlers(root, handlers, true, accepted),
                ]
              } else {
                selectHandlers(root, handlers, false, accepted)
              }
              // A prerender pass cannot attest to the final server bundle.
              if (instance === nitro || nitro.options.static) inventory.handlers = accepted
            },
          })
        })
      }
      attach(nitro)
      nitro.hooks.hook('prerender:init', attach)
      nitro.hooks.hook('compiled', async server => {
        const { output, static: isStatic } = server.options
        if (!inventory.pages || !inventory.handlers) throw new Error('Nuxt or Nitro skipped the CouchFusion build policy')
        if (isStatic) inventory.static = true
        if (!isStatic) await packageServer(root, output.serverDir, target)
        if (isPublic) await checkPublicAssets(output.publicDir)
        await writeFile(resolve(output.dir, 'route-inventory.json'), JSON.stringify(inventory, null, 2) + '\n')
      })
    })
  })
}

/** Keep private route lists and the homepage seed out of the visitor payload. */
function stripEditorConfig({ appConfig, runtimeConfig }) {
  delete appConfig.adminWorkspace
  delete appConfig.uiNavigation
  const client = runtimeConfig.public
  for (const key of ['authLoginPath', 'authDefaultRedirectPath', 'authHiddenPaths', 'authLoginHeading']) delete client[key]
  if (client.analytics) delete client.analytics.admin
  if (runtimeConfig.content) {
    delete runtimeConfig.content.starterHomepage
    // The layer scans the unfiltered source tree for static routes. Preserve
    // its server-only ignore list, but never advertise those pages.
    delete runtimeConfig.content.sitemap
  }
  for (const content of [appConfig.content, client.content]) {
    if (!content) continue
    for (const key of ['controlPlane', 'autoIgnoredPrefixes', 'manualIgnoredPrefixes', 'ignoredPrefixes', 'sitemapStaticRoutes', 'ignore', 'allow', 'allowedPrefixes']) {
      delete content[key]
    }
  }
}

/** Drop live-preview listeners and client-only editor path constants at their sources. */
function visitorCode(root, isClient) {
  return {
    name: 'couchfusion-visitor',
    enforce: 'post',
    transform(code, id) {
      const file = source(root, id.split('?')[0])
      if (file === '../../layers/content/app/composables/useContentLiveUpdates.ts') {
        return 'export const useContentLiveUpdates = () => {}'
      }
      if (isClient && file === '../../layers/content/utils/content-route.ts') {
        return code.replace(/["']\/(admin|builder|k|login)["']\s*,/g, '')
      }
      if (file === '../../layers/content/app/stores/pages.ts') {
        return readOnlyStore(code, this.parse(code))
      }
    },
  }
}

/** Keep the layer's locale and cache handling, without shipping editor actions. */
function readOnlyStore(code, program) {
  const store = program.body.flatMap(node => (node.declaration ?? node).declarations ?? [])
    .find(node => node.id.name === 'useContentPagesStore')
  const options = store?.init?.arguments?.[1]
  const actions = options?.properties?.find(node => node.key?.name === 'actions')?.value
  const reads = actions?.properties?.filter(node => ['fetchPage', 'fetchPageOrThrow'].includes(node.key?.name))
  if (!reads?.some(node => node.key.name === 'fetchPage')) {
    throw new Error('Review the Content store before building the public site')
  }
  const methods = reads.map(node => code.slice(node.start, node.end)).join(',\n')
  return code.slice(0, actions.start) + '{' + methods + '}' + code.slice(actions.end)
}

/** Check static mounts, then fail the build if client code reintroduces editor paths. */
async function checkPublicAssets(directory) {
  for (const entry of await readdir(directory, { recursive: true, withFileTypes: true })) {
    const name = source(directory, resolve(entry.parentPath, entry.name))
    if (!name) continue
    if (/^(admin|builder|k|login|api|live-events|__couchfusion|__nuxt_island)(\.html)?$/i.test(name)) {
      throw new Error('Private or API path in public assets: ' + name)
    }
    if (!entry.isFile() || !/\.(?:m?js|html|json)$/i.test(name)) continue
    const content = await readFile(resolve(directory, name), 'utf8')
    if (/["'`]\/(admin|builder|k|login)(?=[/"'`?#]|$)/i.test(content)) {
      throw new Error('Editor route in public client output: ' + name)
    }
  }
}

/** Validate the artifact and bind admin locally even for direct server launches. */
async function packageServer(root, directory, target) {
  const entry = resolve(directory, 'index.mjs')
  const guard = await readFile(resolve(root, 'build-policy/entry.mjs'), 'utf8')
  await writeFile(resolve(directory, 'couchfusion.mjs'), guard + '\nconfigureServer(' + JSON.stringify(target) + ')\n')
  // Evaluate the guard before Nitro imports plugins or opens its listener.
  await writeFile(entry, "import './couchfusion.mjs'\n" + await readFile(entry, 'utf8'))
}
