import { isAbsolute, posix, relative } from 'node:path'
import { publicSite } from './public.mjs'

/** Use exact, portable project-relative identities, including for layer files. */
export function source(root, file) {
  if (typeof file !== 'string' || !isAbsolute(file)) return null
  return relative(root, file).replaceAll('\\', '/')
}

/** Resolve children against their parent and never inherit approval from it. */
export function selectPages(root, pages, isPublic, inventory, parent = '/') {
  const selected = []
  for (const page of pages) {
    const file = source(root, page.file)
    const fullPath = path => path.startsWith('/') ? path : posix.join(parent, path)
    const path = fullPath(page.path)
    const allowed = route => !/(^|\/)\.{1,2}(\/|$)/.test(route) &&
      publicSite.pages.some(([src, url]) => file === src && fullPath(route) === url)
    if (isPublic && !allowed(page.path)) continue
    const aliases = [page.alias ?? []].flat().filter(alias => typeof alias === 'string')
    if (isPublic) {
      // Nuxt falls back to the component macro for dynamic metadata. Force
      // the checked path and aliases even when definePageMeta used variables.
      const dynamic = page.meta?.__nuxt_dynamic_meta_key
      for (const key of ['path', 'alias', 'redirect']) dynamic?.delete(key)
      page.alias = aliases.filter(allowed)
      delete page.redirect
    }
    inventory.push({ source: file, path, aliases: (isPublic ? page.alias : aliases).map(fullPath) })
    if (page.children) page.children = selectPages(root, page.children, isPublic, inventory, path)
    selected.push(page)
  }
  return selected
}

/** Select scanned and explicitly registered handlers by the same exact triple. */
export function selectHandlers(root, handlers, isPublic, inventory) {
  const selected = []
  for (const original of handlers) {
    const file = source(root, original.handler)
    const { route, method } = original
    let handler = original
    if (isPublic) {
      const match = publicSite.handlers.find(([src, url, verb]) =>
        src === file && url === route && verb === method)
      if (!match || handler.middleware || !route || !(match[3] || method)) continue
      handler = { ...original, method: match[3] || method }
      if (route === '/api/content/pages') {
        handler.handler = root + '/build-policy/public-pages.ts'
      }
      if (route === '/api/imagekit/runtime-config') {
        handler.handler = root + '/build-policy/public-imagekit.ts'
      }
    }
    inventory.push({ source: file, route: route || '*', method: handler.method || '*' })
    selected.push(handler)
  }
  return selected
}
