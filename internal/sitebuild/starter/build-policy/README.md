# Public website and private admin

Use the site's existing package manager. Start development or the private admin once to initialize an empty Content database and any selected homepage. Development keeps all selected layers on one local server.

| Target | Bun | Node.js | Deploy this directory | Local preview |
| --- | --- | --- | --- | --- |
| Visitors | `bun run --bun build:public` | `npm run build:public` | `.output/dist` | `127.0.0.1:3000` |
| Private admin | `bun run --bun build:admin` | `npm run build:admin` | `.output_admin/dist` | `127.0.0.1:3001` |

Use `preview:public` or `preview:admin` in place of the build command to start a local preview. The aliases `build` and `preview` select public. The `generate` command creates a static public export in the public output directory. Rebuild before starting a server preview. Sites that depend on live content or API calls need the server build.

## Deploy each artifact separately

1. Copy the complete directory for each target, including `route-inventory.json`, `public/` and `server/`. Start the service from its own directory with `node server/index.mjs` or `bun server/index.mjs`. Each launcher checks the inventory against its compiled target. Changing `COUCHFUSION_BUILD_TARGET` at runtime cannot switch a service.
2. Connect the public domain **only** to the public service. The admin service binds to IPv4 loopback. Use a separate private origin behind an access-controlled proxy or tunnel. Keep admin assets and routes off the public proxy, including its fallback paths. Keep the layer's editor and administrator checks enabled.
3. Supply environment settings to each service at runtime. Preview loads the site's local `.env`. Production services need their own environment, including `COUCHDB_URL`, `COUCHDB_ADMIN_AUTH` when required by the layers, and `PUBLIC_SITE_URL` where used. Set `NITRO_PORT` or `PORT` to change the listener port. Keep secrets out of public files and client runtime config.
4. Review the inventory for both targets. Check a published page, the visitor actions your site needs, and a draft. Check that the public service returns 404 for sign-in and editor requests even with an editor cookie. Check sign-in and editing through the private origin.

This separation governs HTTP routes. It does not create database identities, configure DNS, or restrict access to an upstream proxy. Use separate least-privilege runtime credentials where the layers support them. The current database utilities still read `COUCHDB_ADMIN_AUTH` for several visitor features.

## Extend the visitor policy

Edit [public.mjs](./public.mjs) in this site, then rebuild. Without an entry, a new page or handler stays in development and admin. Each Vue page needs both its file and resolved URL. Declare aliases and children separately with the full resolved URL. Each API needs its source file, Nitro route and lowercase HTTP method. For example, an approved contact page and its form handler could add these entries to their respective arrays.

```js
// pages
['app/pages/contact.vue', '/contact'],
// handlers
['server/api/contact.post.ts', '/api/contact', 'post'],
```

Keep writes under `/api/`. Review input handling and data access before adding an endpoint. Only explicitly listed plugins, middleware and layouts are included alongside the Nuxt and Pinia runtime. This starter disables public WebSocket upgrades, scheduled tasks and layer route rules. Treat files placed in the site's `public/` as public. Reserved static paths or editor URLs in client output stop the build.

The Content catch-all serves published, public pages at runtime. The public page API requires a single path, for example `/api/content/pages?path=/`. It accepts locale and cache-buster parameters. Collection reads, drafts, restricted pages, editor previews and writes stay private. ImageKit directives read only public configuration. Review visitor product listings, cash-on-delivery orders, analytics collection and tracking links if you enable those layers. Payment administration and other unlisted APIs stay private.

Run `node --test build-policy/policy.test.mjs` or `bun test build-policy/policy.test.mjs` after policy changes. When updating Nuxt, Nitro or the layers, build both targets with a temporary unlisted page, alias and API and confirm they only appear in the admin route table. Remove the fixtures and rebuild before deploying.
