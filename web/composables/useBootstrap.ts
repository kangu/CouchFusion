import { createGlobalState } from '@vueuse/core'
import { computed, ref } from 'vue'
import type { Bootstrap, BootstrapCapability } from '../types/api'

interface BootstrapApi {
  get<T>(path: string): Promise<T>
}

/**
 * Loads `GET /bootstrap` once and answers capability questions.
 * The Go backend returns only `{version}`, so every capability check is false there
 * and Rust-only UI (dev sessions, delete, generate, git) stays hidden.
 */
export function createBootstrap(api: BootstrapApi) {
  const state = ref<Bootstrap>()
  const error = ref('')
  let pending: Promise<Bootstrap | undefined> | undefined

  function load(force = false): Promise<Bootstrap | undefined> {
    if (pending) return pending
    if (!force && (state.value || error.value)) return Promise.resolve(state.value)
    state.value = undefined
    error.value = ''
    pending = api.get<Bootstrap>('/bootstrap')
      .then((value) => {
        state.value = value
        error.value = ''
        return value
      })
      .catch((cause: unknown) => {
        error.value = cause instanceof Error ? cause.message : 'Bootstrap unavailable.'
        return undefined
      })
      .finally(() => { pending = undefined })
    return pending
  }

  function has(capability: BootstrapCapability) {
    return state.value?.capabilities?.includes(capability) ?? false
  }

  const isRust = computed(() => state.value?.backend === 'rust')
  const isLocal = computed(() => {
    const info = state.value
    if (!info || typeof info.version !== 'string' || !info.version.trim()) return false
    // Older Go launchers advertise only a version. An unknown backend or a
    // managed workspace must never acquire local write access by inference.
    return info.backend === 'go' || Object.keys(info).length === 1
  })

  return { state, error, load, has, isRust, isLocal }
}

const useBootstrapState = createGlobalState(() => createBootstrap(useApi()))

export function useBootstrap() {
  const bootstrap = useBootstrapState()
  if (import.meta.client) void bootstrap.load()
  return bootstrap
}
