import { createError, defineEventHandler } from 'h3'
import { buildCouchEnvSection, readCouchConfigValues, resolveRuntimeAppSlug } from '#database/utils/couch-config'

/** Provide the image directives with just their public settings, without loading the upload key. */
async function loadSettings() {
  const section = buildCouchEnvSection(resolveRuntimeAppSlug(useRuntimeConfig()))
  const values = await readCouchConfigValues(section, ['imagekit_public_key', 'imagekit_url_endpoint', 'imagekit_folder'])
  const publicKey = values.imagekit_public_key?.trim()
  const urlEndpoint = values.imagekit_url_endpoint?.trim().replace(/\/$/, '')
  if (!publicKey || !urlEndpoint) {
    throw createError({ statusCode: 503, statusMessage: 'ImageKit public configuration is incomplete' })
  }
  return { publicKey, urlEndpoint, folder: values.imagekit_folder?.trim().replace(/^\/+|\/+$/g, '') }
}

let settings: ReturnType<typeof loadSettings> | undefined
export default defineEventHandler(() => {
  settings ??= loadSettings().catch(error => {
    settings = undefined
    throw error
  })
  return settings
})
