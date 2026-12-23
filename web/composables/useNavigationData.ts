import { computed, inject, nextTick, provide, ref, shallowRef, watch, type ComputedRef, type InjectionKey } from 'vue'
import { useDocumentVisibility } from '@vueuse/core'
import { ApiClientError } from './useApi'
import type { WorkspaceDetail } from '../types/api'
import { sessionActivity, type ActivityWindow } from '../utils/navigation'

export const workspaceActivityKey: InjectionKey<ComputedRef<ActivityWindow | undefined>> = Symbol('workspaceActivity')
const inspectKey: InjectionKey<(id: string) => Promise<WorkspaceDetail>> = Symbol('inspectWorkspace')

// Overview, Sites and Layers read from disk on entry. Give the navigation
// tree the same inspection, including any changes made outside this tab.
export function useWorkspaceReader() {
  const api = useApi()
  return inject(inspectKey, (id: string) => api.get<WorkspaceDetail>(`/workspaces/${encodeURIComponent(id)}`))
}

// The layout owns the only refresh loop. The site list consumes its summary.
// No polling of individual sites, log streams or filesystem inventories.
export function useNavigationData() {
  const api = useApi()
  const selection = useWorkspace()
  const bootstrap = useBootstrap()
  const session = useApiSession()
  const store = useActivityStore()
  const visibility = useDocumentVisibility()
  const workspace = computed(() => selection.ready.value && !session.expired.value
    ? selection.workspaces.value.find(entry => entry.id === selection.activeWorkspaceId.value)
    : undefined)
  const id = computed(() => workspace.value?.available !== false && (bootstrap.isLocal.value || bootstrap.isManaged.value)
    ? workspace.value?.id : undefined)
  const inventory = shallowRef<WorkspaceDetail>()
  const inventoryError = ref(false)
  const revision = ref(0)
  const siteUpdates = computed(() => store.jobs.value
    .filter(job => job.workspaceId === id.value && job.status === 'succeeded' && ['site.create', 'layer.create'].includes(job.type))
    .map(job => job.id).join('/'))

  let inspection = 0
  async function inspect(key: string, passive = false) {
    const request = ++inspection
    inventoryError.value = false
    const query = passive && bootstrap.isLocal.value ? '?view=navigation' : ''
    try {
      const result = await api.get<WorkspaceDetail>(`/workspaces/${encodeURIComponent(key)}${query}`)
      if (request === inspection && result.id === id.value) inventory.value = result
      return result
    } catch (cause) {
      if (request === inspection && key === id.value) inventoryError.value = true
      throw cause
    }
  }
  provide(inspectKey, inspect)
  watch([id, siteUpdates, revision], async ([key]) => {
    const request = ++inspection
    if (inventory.value?.id !== key) inventory.value = undefined
    inventoryError.value = false
    if (!key) return
    // Let an incoming page start its own inspection before scheduling one.
    await nextTick()
    if (request === inspection) await inspect(key, true).catch(() => undefined)
  }, { immediate: true })

  const summary = shallowRef<ActivityWindow>()
  const now = ref(Date.now())
  const legacy = ref(false)
  const unavailable = ref(false)
  const changes = computed(() => [
    ...store.jobs.value.map(job => `${job.id}/${job.status}`),
    ...store.processes.value.map(process => `${process.id}/${process.status}/${process.urls?.length}`),
  ].join(' '))
  const activity = computed(() => {
    if (!bootstrap.isLocal.value) return undefined
    if (!id.value || legacy.value) return sessionActivity(id.value, store.jobs.value, store.processes.value, now.value)
    return summary.value
  })
  watch([id, visibility, changes, bootstrap.isLocal, revision], ([key, visible, , local], previous, onCleanup) => {
    if (previous[0] !== key || !local) {
      summary.value = undefined
      legacy.value = false
      unavailable.value = false
    }
    if (!local || visible === 'hidden') return
    let stale = false
    let timer: ReturnType<typeof setTimeout>
    onCleanup(() => { stale = true; clearTimeout(timer) })
    async function refresh() {
      now.value = Date.now()
      if (key && !legacy.value) {
        try {
          const result = await api.get<ActivityWindow>(`/workspaces/${encodeURIComponent(key)}/activity`)
          if (stale) return
          if (!Array.isArray(result?.buckets) || result.buckets.length !== 48 || !result.running) throw new Error()
          summary.value = result
          unavailable.value = false
        } catch (cause) {
          if (stale) return
          summary.value = undefined
          legacy.value = cause instanceof ApiClientError && cause.code === 'not_found'
          unavailable.value = !legacy.value
        }
      }
      if (!stale) timer = setTimeout(refresh, key && !legacy.value ? 10_000 : 30_000)
    }
    void refresh()
  }, { immediate: true })

  return {
    id, workspace, inventory, inventoryError, activity, unavailable,
    retry: () => { revision.value++ },
  }
}
