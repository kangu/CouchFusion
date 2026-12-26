import { defineEventHandler, isError, setHeader } from 'h3'
import activeFonts from '#content/server/api/content/fonts/preload.get'
import starter from '../../../../starter-homepage.json'

// An unused content database has no applied font profile. Keep the normal
// profile and its cache version authoritative as soon as one is available.
const bundled: Record<string, string[]> = {
  stillwater: ['tenor-sans', 'figtree'],
  forma: ['public-sans'],
  offset: ['anybody', 'familjen-grotesk'],
}

export default defineEventHandler(async (event) => {
  try {
    return await activeFonts(event)
  } catch (error) {
    const families = bundled[starter.template]
    if (!families || !isError(error) || error.statusCode !== 404 ||
      !error.statusMessage?.startsWith('No active font face')) throw error

    setHeader(event, 'cache-control', 'no-store')
    return {
      success: true,
      runtimeCssVersion: 0,
      preloads: families.map(name => ({ id: name, href: '/fonts/starter/' + name + '.woff2' })),
    }
  }
})
