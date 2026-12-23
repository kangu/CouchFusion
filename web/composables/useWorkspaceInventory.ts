import type { JobSnapshot, WorkspaceDetail } from '../types/api'
import type { LayerFormValue } from '../components/provision/LayerWizard.vue'
import type { SiteFormValue } from '../components/provision/SiteProvisionForm.vue'

export function useWorkspaceInventory(kind: 'sites' | 'layers') {
  const route = useRoute()
  const api = useApi()
  const activity = useActivityStore()
  const id = computed(() => String(route.params.workspaceId))
  const path = computed(() => `/workspaces/${encodeURIComponent(id.value)}`)
  const { effective, bootstrap, error: settingsError, load: reloadSettings } = useConfigResource(id)
  const workspace = ref<WorkspaceDetail>()
  const error = ref('')
  const submitError = ref('')
  const wizard = ref(false)
  const busy = ref(false)
  watch(wizard, () => { submitError.value = '' })

  async function load() {
    error.value = ''
    try {
      workspace.value = await api.get<WorkspaceDetail>(path.value)
    } catch (cause) {
      error.value = bootstrap.isLocal.value ? describeLocalError(cause)
        : cause instanceof Error ? cause.message : `Could not load ${kind}.`
    }
  }

  async function create(value: SiteFormValue | LayerFormValue) {
    if (busy.value || !bootstrap.isLocal.value || !effective.value) return
    busy.value = true
    submitError.value = ''
    try {
      const job = await api.post<JobSnapshot>(`${path.value}/${kind}`, value)
      activity.trackJob(job)
      wizard.value = false
      await navigateTo('/activity')
    } catch (cause) {
      submitError.value = describeLocalError(cause)
    } finally {
      busy.value = false
    }
  }

  onMounted(load)
  return {
    id, workspace, error, load, local: bootstrap.isLocal,
    wizard, busy, submitError, create, effective, settingsError, reloadSettings,
  }
}
