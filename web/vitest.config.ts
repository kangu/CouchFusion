import { configDefaults, defineConfig } from 'vitest/config'
import vue from '@vitejs/plugin-vue'

export default defineConfig({
  plugins: [vue()],
  test: {
    environment: 'happy-dom',
    setupFiles: ['./tests/nuxt-components.ts'],
    exclude: [...configDefaults.exclude, 'e2e/**', 'output/**'],
    clearMocks: true,
    restoreMocks: true,
  },
})
