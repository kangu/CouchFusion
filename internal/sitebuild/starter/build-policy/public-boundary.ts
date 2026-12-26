import { createError, defineEventHandler, getRequestURL } from 'h3'

/** Keep the CMS catch-all from serving a page at a reserved application URL. */
export function privatePath(path: string): boolean {
  return /^\/(?:admin|builder|k|login|live-events|__couchfusion|__nuxt_island)(?:\/|$)/i.test(path)
}

/** The visitor process has no editor identity, even for SSR subrequests. */
export default defineEventHandler(event => {
  let pathname: string
  try {
    pathname = decodeURIComponent(getRequestURL(event).pathname).replace(/\/{2,}/g, '/')
  } catch {
    throw createError({ statusCode: 404, statusMessage: 'Not found' })
  }
  // Content can prefix a route with a configured language. Check that path
  // too, even if the CMS catch-all would render an empty shell for it.
  const { content } = useRuntimeConfig(event).public
  const slash = pathname.indexOf('/', 1)
  const prefix = slash > 0 ? pathname.slice(1, slash).toLowerCase() : ''
  const locales = content?.i18n?.locales
  const localized = prefix && Array.isArray(locales) && locales.includes(prefix) && privatePath(pathname.slice(slash))
  // The Nuxt renderer also handles unmatched POST requests. Visitor writes
  // are exclusively API handlers, with their verbs checked at compilation.
  if (privatePath(pathname) || localized || (!pathname.startsWith('/api/') && !['GET', 'HEAD'].includes(event.method))) {
    throw createError({ statusCode: 404, statusMessage: 'Not found' })
  }
  delete event.node.req.headers.authorization
  const headers = event.node.req.headers
  if (headers.cookie) {
    headers.cookie = headers.cookie.split(';').filter(part => !part.trim().startsWith('AuthSession=')).join(';')
  }
})
