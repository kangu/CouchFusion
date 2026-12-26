import { defineAsyncComponent } from 'vue'

/**
 * Register before the Content layer supplies its default. The native field
 * still owns URLs, transforms and uploads. The starter adds a local chooser
 * that requires no ImageKit account or write access to the filesystem.
 */
export default defineNuxtPlugin({
  name: 'starter-images',
  enforce: 'pre',
  setup({ vueApp }) {
    if (!vueApp.component('ContentImageField')) {
      vueApp.component('ContentImageField', defineAsyncComponent(() => import('../components/StarterImageField.vue')))
    }
  },
})
