import { readFileSync } from 'node:fs'

/** The compiler appends a call with the literal target before Nitro starts. */
export function configureServer(target) {
  const inventory = JSON.parse(readFileSync(new URL('../route-inventory.json', import.meta.url), 'utf8'))
  if (inventory.static || inventory.target !== target) throw new Error('CouchFusion route inventory does not match the compiled server')
  if (target === 'admin') {
    delete process.env.NITRO_UNIX_SOCKET
    process.env.NITRO_HOST = '127.0.0.1'
    process.env.NUXT_COUCH_URL ||= process.env.COUCHDB_URL || 'http://localhost:5984'
    process.env.NUXT_COUCH_ADMIN_AUTH ||= process.env.COUCHDB_ADMIN_AUTH || ''
  }
  process.env.NITRO_PORT ||= process.env.PORT || (target === 'admin' ? '3001' : '3000')
  if (process.env.PUBLIC_SITE_URL) process.env.NUXT_PUBLIC_SITE_URL ||= process.env.PUBLIC_SITE_URL
}
