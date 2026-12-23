import { computed, ref, toValue, watch, type MaybeRefOrGetter } from 'vue'
import { ApiClientError } from './useApi'
import type { EffectiveConfig } from '../types/api'

// Empty ID requests global defaults, undefined waits for a workspace selection.
export function useConfigResource(id: MaybeRefOrGetter<string | undefined> = '') {
  const api = useApi()
  const bootstrap = useBootstrap()
  const effective = ref<EffectiveConfig>()
  const loading = ref(false)
  const error = ref('')
  const path = computed(() => {
    const value = toValue(id)
    if (!bootstrap.isLocal.value || value === undefined) return ''
    return value ? `/workspaces/${encodeURIComponent(value)}/config` : '/config'
  })
  let request = 0

  async function load() {
    const current = ++request
    error.value = ''
    loading.value = Boolean(path.value)
    if (!path.value) return
    try {
      const result = await api.get<EffectiveConfig>(path.value)
      if (current === request) effective.value = result
      return result
    } catch (cause) {
      if (current === request) error.value = describeLocalError(cause)
    } finally {
      if (current === request) loading.value = false
    }
  }

  watch(path, () => {
    // Keep an open draft and its reviewed revision visible after a 401.
    if (bootstrap.localSessionLost.value) {
      request++
      loading.value = false
      return
    }
    effective.value = undefined
    void load()
  }, { immediate: true })
  return { effective, loading, path, load, error, bootstrap }
}

export function describeLocalError(cause: unknown) {
  if (!(cause instanceof ApiClientError)) return 'Could not reach CouchFusion. Check the local server and try again.'
  if (cause.fields?.['agent.provider']) return cause.fields['agent.provider']
  if (cause.code === 'config') return 'Check the settings file for invalid values, unknown default modules, linked files or shared YAML keys. No changes were saved.'
  return cause.message
}
