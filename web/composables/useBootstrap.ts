import { createGlobalState } from '@vueuse/core'
import { computed, ref } from 'vue'
import type { Bootstrap, BootstrapCapability, DeploymentMode } from '../types/api'
import { createApiSession, useApiSession } from './useApi'

interface BootstrapApi {
  get<T>(path: string): Promise<T>
}

function deploymentMode(info: Bootstrap): DeploymentMode | undefined {
  if (!info || typeof info.version !== 'string' || !info.version.trim()) return
  if (info.capabilities !== undefined && (!Array.isArray(info.capabilities) || info.capabilities.some(c => typeof c !== 'string'))) return
  if (info.mode === 'managed') return 'managed'
  if (info.mode === 'local') {
    // Managed workspace metadata must never unlock local provisioning.
    if (info.backend !== undefined && info.backend !== 'go') return
    if ('workspaceId' in info || 'siteId' in info || 'devOrigins' in info || info.capabilities?.length) return
    return 'local'
  }
  if (info.mode !== undefined) return
  if (info.backend === 'rust') return 'managed'
  // Only the two known legacy launcher shapes imply local authority.
  const keys = Object.keys(info)
  if (keys.length === 1 || (info.backend === 'go' && keys.length === 2)) return 'local'
}

export function createBootstrap(api: BootstrapApi, session = createApiSession()) {
  const state = ref<Bootstrap>()
  const error = ref('')
  let pending: Promise<Bootstrap | undefined> | undefined

  function load(force = false): Promise<Bootstrap | undefined> {
    if (pending) return pending
    if (!force && (state.value || error.value)) return Promise.resolve(state.value)
    state.value = undefined
    if (force) session.expired.value = false
    error.value = ''
    pending = api.get<Bootstrap>('/bootstrap')
      .then((value) => {
        session.mode.value = deploymentMode(value)
        if (!session.mode.value) throw new Error('Unrecognized workbench configuration.')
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
    return isManaged.value && (state.value?.capabilities?.includes(capability) ?? false)
  }

  const mode = computed(() => state.value && session.mode.value)
  const isManaged = computed(() => mode.value === 'managed' && !session.expired.value)
  const isLocal = computed(() => mode.value === 'local' && !session.expired.value)
  const localSessionLost = computed(() => mode.value === 'local' && session.expired.value)
  return { state, error, load, has, isManaged, isLocal, localSessionLost }
}

const useBootstrapState = createGlobalState(() => createBootstrap(useApi(), useApiSession()))

export function useBootstrap() {
  const bootstrap = useBootstrapState()
  if (import.meta.client) void bootstrap.load()
  return bootstrap
}
