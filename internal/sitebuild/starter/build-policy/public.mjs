/**
 * Visitor surface for this site. Paths are relative to the app root.
 * Approve each Vue path (including aliases and children) and each Nitro
 * method separately. Everything else stays in development and admin.
 */
export const publicSite = {
  pages: [
    ['app/pages/[...slug].vue', '/:slug(.*)*'],
    ['app/pages/index.vue', '/'],
    // The starter serves the welcome component directly without Content.
    ['app/components/content/AnalyticsExample.vue', '/'],
    ['app/components/StarterWelcome.vue', '/'],
  ],
  handlers: [
    ['../../layers/content/server/api/content/pages.get.ts', '/api/content/pages', 'get'],
    ['../../layers/content/server/api/content/global-components.get.ts', '/api/content/global-components', 'get'],
    ['../../layers/content/server/api/content/fonts/active/[key].get.ts', '/api/content/fonts/active/:key', 'get'],
    ['../../layers/content/server/api/content/fonts/asset/[name].get.ts', '/api/content/fonts/asset/:name', 'get'],
    ['../../layers/content/server/api/content/fonts/preload.get.ts', '/api/content/fonts/preload', 'get'],
    ['server/api/content/fonts/preload.get.ts', '/api/content/fonts/preload', 'get'],
    ['../../layers/content/server/api/content/fonts/runtime.css.get.ts', '/api/content/fonts/runtime.css', 'get'],
    ['../../layers/content/server/api/content/theme/runtime.css.get.ts', '/api/content/theme/runtime.css', 'get'],
    ['../../layers/analytics/server/api/stats.options.ts', '/api/stats', 'options'],
    ['../../layers/analytics/server/api/stats.post.ts', '/api/stats', 'post'],
    // These three layer files have no method suffix. Narrow them to GET.
    ['../../layers/analytics/server/routes/a.js.ts', '/a.js', undefined, 'get'],
    ['../../layers/analytics/server/routes/l/[slug].ts', '/l/:slug', undefined, 'get'],
    ['../../layers/analytics/server/api/analytics/p/[token].ts', '/api/analytics/p/:token', undefined, 'get'],
    ['../../layers/imagekit/server/api/imagekit/runtime-config.get.ts', '/api/imagekit/runtime-config', 'get'],
    ['../../layers/orders/server/api/store/products/index.get.ts', '/api/store/products', 'get'],
    ['../../layers/orders/server/api/store/products/[slug].get.ts', '/api/store/products/:slug', 'get'],
    ['../../layers/orders/server/api/orders/cash-on-delivery.post.ts', '/api/orders/cash-on-delivery', 'post'],
  ],
  plugins: [
    '../../layers/content/app/plugins/content-runtime-fonts.ts',
    '../../layers/content/app/plugins/content-runtime-theme.ts',
    '../../layers/content/app/plugins/content-locale-html-lang.ts',
    '../../layers/content/app/plugins/register-project-content-components.ts',
    '../../layers/content/app/plugins/register-runtime-content-components.ts',
    '../../layers/analytics/plugins/analytics.client.ts',
    '../../layers/analytics/plugins/analytics.server.ts',
    '../../layers/analytics/plugins/component-analytics.client.ts',
    '../../layers/imagekit/plugins/imagekit-directive.ts',
    '../../layers/imagekit/plugins/lazy.ts',
    '../../layers/imagekit/plugins/lazy-background.ts',
  ],
  middleware: ['../../layers/content/app/middleware/content.global.ts'],
  layouts: ['app/layouts/default.vue'],
  // Database initialization, API credentials, account feeds and jobs run on admin.
  serverPlugins: [],
}
