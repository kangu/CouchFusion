import { useContentPagesStore } from '#content/app/stores/pages'
import { createDocumentFromTree } from '#content/app/utils/contentBuilder'

// The editor loads / in a frame even before it has a page to select. Give
// that frame a live, empty canvas before Content's normal 404 middleware.
// The request-local preview store accepts subsequent Builder updates. It
// never saves a document and ordinary requests still get the normal 404.
export default defineNuxtPlugin(async () => {
  if (useRuntimeConfig().content?.starterHomepage !== false || useRequestHeader('sec-fetch-dest') !== 'iframe' ||
    useRequestHeader('sec-fetch-site') !== 'same-origin') return
  const url = useRequestURL()
  if (url.pathname !== '/' || url.searchParams.get('inline-preview') !== '1') return

  const pages = useContentPagesStore()
  try {
    await pages.fetchPage('/')
  } catch (error) {
    if (!error || typeof error !== 'object' || !('statusCode' in error) || error.statusCode !== 404) throw error
    pages.applyLiveDocument(createDocumentFromTree([], {
      path: '/', title: '', seoTitle: '', seoDescription: '', navigation: false,
      publicationState: 'draft', extension: 'md',
    }, { spacing: 'none' }))
  }
})
