import { createError, defineEventHandler, getQuery } from 'h3'
import readPage from '#content/server/api/content/pages.get'
import { parseContentRouteAccessPolicy } from '#content/utils/route-access'
import { privatePath } from './public-boundary'

/**
 * Reuse the layer's localization and publication rules, without its listing or
 * draft-preview modes. The layer uses h3's getQuery and treats a missing,
 * empty or repeated path as a request for the entire collection.
 */
export default defineEventHandler(async event => {
  const missing = () => createError({ statusCode: 404, statusMessage: 'Page not found' })
  const query = getQuery(event)
  if (typeof query.path !== 'string' || !/^\/(?!\/)/.test(query.path) ||
    query.path !== query.path.trim() || /[?#\\]/.test(query.path) || privatePath(query.path) ||
    Object.entries(query).some(([key, value]) => !['path', 'locale', '_ts'].includes(key) || typeof value !== 'string')) {
    throw missing()
  }

  delete event.node.req.headers.cookie
  const result = await readPage(event)
  const page = 'page' in result ? result.page : null
  if (!page || page.publicationState !== 'published') throw missing()
  const { locale, defaultLocale } = page.localization
  const path = locale === defaultLocale ? page.path : page.path.slice(locale.length + 1)
  if (privatePath(path) || parseContentRouteAccessPolicy(page.meta, path).status !== 'public') throw missing()
  return result
})
