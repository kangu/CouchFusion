import { createGlobalState, useLocalStorage } from '@vueuse/core'
import { ref, watch, type Ref } from 'vue'
import type { WorkspaceSummary } from '../types/api'

type WorkspaceIdentity = Pick<WorkspaceSummary, 'id'> & Partial<WorkspaceSummary>

export function createWorkspaceSelection(loadWorkspaces: () => Promise<WorkspaceIdentity[]>, storage: Ref<string | null>) {
  const activeWorkspaceId = ref<string | null>(storage.value)
  const ready = ref(false)
  const loading = ref(false)
  const workspaces = ref<WorkspaceIdentity[]>([])

  watch(activeWorkspaceId, (value) => {
    storage.value = value
  })

  function updateRegistry(entries: WorkspaceIdentity[]) {
    workspaces.value = entries
    if (activeWorkspaceId.value && !entries.some(({ id }) => id === activeWorkspaceId.value)) {
      activeWorkspaceId.value = null
      storage.value = null
    }
    ready.value = true
  }

  let generation = 0
  async function validate() {
    const request = ++generation
    loading.value = true
    try {
      const entries = await loadWorkspaces()
      if (request === generation) updateRegistry(entries)
    } finally {
      if (request === generation) loading.value = false
    }
  }

  function syncRegistry(entries: WorkspaceIdentity[]) {
    generation++
    loading.value = false
    updateRegistry(entries)
  }

  function select(workspaceId: string | null) {
    if (workspaceId !== null && ready.value && !workspaces.value.some(({ id }) => id === workspaceId)) return false
    activeWorkspaceId.value = workspaceId
    return true
  }

  return { activeWorkspaceId, ready, loading, workspaces, validate, select, syncRegistry }
}

const useWorkspaceState = createGlobalState(() => {
  const api = useApi()
  const storage = useLocalStorage<string | null>('couchfusion.active-workspace', null)
  const selection = createWorkspaceSelection(() => api.get<WorkspaceSummary[]>('/workspaces'), storage)
  // Only commit a new selection once every navigation guard (including
  // unsaved configuration) accepted the route.
  useRouter().afterEach((to, _from, failure) => {
    if (!failure && typeof to.params.workspaceId === 'string') selection.select(to.params.workspaceId)
  })
  return selection
})

export function useWorkspace() {
  const state = useWorkspaceState()
  if (import.meta.client && !state.ready.value && !state.loading.value) {
    // The active page handles unavailable sessions and offers a retry.
    void state.validate().catch(() => undefined)
  }
  return state
}
