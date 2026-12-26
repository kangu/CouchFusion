<script setup lang="ts">
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import { ApiClientError } from '../composables/useApi'
import JobStatus from '../components/activity/JobStatus.vue'
import { editorSetupPending, shouldRefreshComponents, workspaceCreated } from '../utils/job'
import { isAbsolutePath, runtimeLabels } from '../utils/configuration'
import LogViewer from '../components/activity/LogViewer.vue'
import HomepageChooser from '../components/provision/HomepageChooser.vue'
import SiteProvisionForm from '../components/provision/SiteProvisionForm.vue'
import ComponentGenerator from '../components/sites/ComponentGenerator.vue'
import ComponentPreviewOverlay from '../components/sites/ComponentPreviewOverlay.vue'
import RunningSite from '../components/sites/RunningSite.vue'
import AgentHealthCard from '../components/system/AgentHealthCard.vue'
import HealthCard from '../components/system/HealthCard.vue'
import WorkspaceForm from '../components/workspaces/WorkspaceForm.vue'
import { builderURL, deriveOnboardingMilestone, needsSystemSettings, validatedDevURL } from '../composables/useOnboarding'
import type { SiteFormValue } from '../components/provision/SiteProvisionForm.vue'
import type { WorkspaceFormValue } from '../components/workspaces/WorkspaceForm.vue'
import type {
  AgentConversation,
  ComponentPreviewHost,
  ComponentRegistryResponse,
  ContentComponent,
  JobSnapshot,
  ProcessSnapshot,
  Site,
  SystemHealth,
  TaskRunResult,
  WorkspaceDetail,
  WorkspaceSummary,
} from '../types/api'

const api = useApi()
const onboarding = useOnboarding()
const bootstrap = useBootstrap()
const activity = useActivityStore()
const selection = useWorkspace()
const inspectWorkspace = useWorkspaceReader()
const agent = useAgentConversation()
const health = ref<SystemHealth>()
const workspaces = ref<WorkspaceSummary[]>([])
const workspace = ref<WorkspaceDetail>()
const selectedSite = ref<Site>()
const registry = ref<ComponentRegistryResponse>({ status: 'missing', components: [], canRebuild: false })
const registryReadFailed = ref(false)
const previewHost = ref<ComponentPreviewHost>({ status: 'stopped' })
const process = ref<ProcessSnapshot>()
const activeJob = ref<JobSnapshot>()
const workspaceMethods = [
  { id: 'initialize', label: 'Initialize new' },
  { id: 'register', label: 'Register existing' },
] as const
const workspaceMode = ref<typeof workspaceMethods[number]['id']>('initialize')
const busy = ref('load')
const error = ref('')
const announcement = ref('')
const previewComponent = ref<ContentComponent>()
const previewed = ref<ContentComponent>()
const requestedGeneration = ref('')
const previewOpenedThisSession = computed(() => Boolean(previewed.value && previewed.value === generatedComponent.value
  && previewHost.value.status === 'ready' && !requestedGeneration.value && !agent.busy.value && !busy.value))
const placementChecked = ref(false)
const lastInitializePayload = ref<WorkspaceFormValue>()
const recoveredRoot = ref('')
const stepHeading = ref<HTMLElement>()
const inspectedStep = ref(1)
const cancelling = ref(false)
const reconnecting = ref(false)
const finishing = ref(false)
let jobRead = 0
let registryRead = 0
const jobFailure = ref<HTMLElement>()
const jobRunning = computed(() => reconnecting.value || finishing.value || Boolean(activeJob.value && !terminal(activeJob.value.status)))
function installState(component: string) {
  const job = activeJob.value
  if (!jobRunning.value || job?.type !== `dependency.install.${component}`) return ''
  if (reconnecting.value) return 'Reconnecting'
  if (finishing.value) return 'Checking installation'
  if (cancelling.value || job.status === 'stopping') return 'Stopping'
  return job.status === 'queued' ? 'Queued' : 'Installing'
}
useHead({ link: [{ rel: 'stylesheet', href: '/fonts/figtree/font.css' }] })
let jobTimer: ReturnType<typeof setTimeout> | undefined
let closed = false
let processTimer: ReturnType<typeof setTimeout> | undefined
let previewTimer: ReturnType<typeof setTimeout> | undefined

const state = computed(() => onboarding.state.value)
const configuring = computed(() => needsSystemSettings(state.value))
const globalSettings = useConfigResource(() => state.value && !configuring.value ? '' : undefined)
const localSettings = useConfigResource(() => state.value?.workspaceId || undefined)
const globalConfig = computed(() => globalSettings.effective.value?.config)
const localConfig = computed(() => localSettings.effective.value?.config)
const defaultRuntime = computed(() => localConfig.value?.workspace.runtime ?? globalConfig.value?.workspace.runtime ?? 'bun')
// Once a site is selected its toolchain stays independent of future defaults.
const runtime = computed(() => selectedSite.value ? selectedSite.value.runtime ?? 'bun' : defaultRuntime.value)
const existingComponent = ref('')
const workspaceValid = computed(() => Boolean(workspace.value?.available && workspace.value.id === state.value?.workspaceId))
const siteValid = computed(() => Boolean(selectedSite.value && compatibleSite(selectedSite.value)))
const homepage = computed(() => selectedSite.value?.homepage)
const componentValid = computed(() => registry.value.status === 'ready' && registry.value.components.some(item => item.id === state.value?.componentId))
const currentStep = computed(() => deriveOnboardingMilestone({
  runtime: runtime.value,
  state: state.value,
  health: health.value,
  workspaceValid: workspaceValid.value,
  siteValid: siteValid.value,
  process: process.value,
  componentValid: componentValid.value,
  homepage: homepage.value?.template,
  dependenciesInstalled: selectedSite.value?.dependenciesInstalled,
}))
const devURL = computed(() => validatedDevURL(process.value))
const startingDev = computed(() => busy.value === 'dev' || (process.value?.status === 'running' && !devURL.value))
const installingSite = computed(() => busy.value === 'install' || (jobRunning.value && activeJob.value?.taskId === 'install'))
const setupJobComplete = computed(() => activeJob.value?.status === 'succeeded' && (
  (activeJob.value.type === 'site.create' && currentStep.value >= 4) ||
  (activeJob.value.taskId === 'install' && selectedSite.value?.dependenciesInstalled)
))
const handoffURL = computed(() => builderURL(process.value))
const generatedComponent = computed(() => registry.value.components.find(item => item.id === state.value?.componentId))
const milestones = computed(() => [
  ['Prepare local tools', `Git, ${runtimeLabels[runtime.value]}, and CouchDB`],
  ['Connect workspace', 'Initialize new or register exact path'],
  ['Create or select site', 'Content and Auth enabled'],
  ...(homepage.value ? [
    ['Install dependencies', 'Prepare your site and build the component registry.'],
    ['Choose a homepage', 'Start empty or choose a page you can edit in Builder.'],
    ['Run your site', 'Start the dev server and open Content Builder.'],
  ] as const : [
    ['Run locally', 'Install dependencies, then start the dev server.'],
    ['Create and preview', 'Generate a component or choose an existing one'],
    ['Place and verify', 'Save the homepage in Content Builder'],
  ] as const),
] as const)
const currentMilestone = computed(() => milestones.value[currentStep.value - 1]!)

onMounted(load)
onBeforeUnmount(() => {
  closed = true
  if (jobTimer) clearTimeout(jobTimer)
  if (processTimer) clearTimeout(processTimer)
  if (previewTimer) clearTimeout(previewTimer)
  agent.close()
})

watch(currentStep, async (step, previous) => {
  if (step === previous) return
  announcement.value = `Milestone ${step}: ${milestones.value[step - 1]![0]}`
  inspectedStep.value = step
  await nextTick()
  stepHeading.value?.focus()
})

// A history snapshot must not override a manual selection. Only a turn
// requested from this step may replace the component being previewed.
async function generate(prompt: string, followUp = false) {
  if (!bootstrap.isLocal.value || agent.busy.value || busy.value) return
  const site = siteBase()
  try {
    const turn = await (followUp ? agent.followUp(prompt) : agent.create(prompt))
    if (site !== siteBase() || closed) return
    requestedGeneration.value = turn.id
    previewed.value = undefined
  } catch {
    // The conversation client displays the provider or session error.
  }
}

watch([requestedGeneration, agent.conversation], async ([requested, turn]) => {
  if (!requested) return
  if (turn?.id !== requested || turn.status === 'failed' || turn.status === 'interrupted') {
    requestedGeneration.value = ''
    return
  }
  if (turn.status !== 'ready') return
  requestedGeneration.value = ''
  if (turn.lastTurn?.status !== 'completed' || turn.registry.state !== 'succeeded') return
  const component = turn.registry.generatedComponentId || turn.generatedComponentId
  const site = siteBase()
  busy.value = 'component'
  try {
    const result = await loadRegistry()
    if (!result || !component || closed || site !== siteBase()) return
    await act('select_component', component)
    existingComponent.value = ''
  } catch (cause) {
    error.value = message(cause, 'Could not refresh the generated component.')
  } finally {
    busy.value = ''
  }
})

watch(() => [state.value?.workspaceId, state.value?.siteId, state.value?.componentId] as const, (current, previous) => {
  if (current.every((value, i) => value === previous[i])) return
  previewed.value = undefined
  previewComponent.value = undefined
  placementChecked.value = false
  if (current[0] !== previous[0] || current[1] !== previous[1]) requestedGeneration.value = ''
})

async function load() {
  busy.value = 'load'
  error.value = ''
  try {
    await bootstrap.load()
    if (!bootstrap.isLocal.value) return
    await onboarding.load(true)
    if (state.value?.status === 'paused') await onboarding.dispatch({ action: 'resume' })
    if (configuring.value) return
    const [healthResult, workspacesResult] = await Promise.all([
      api.get<SystemHealth>('/system/health'),
      api.get<WorkspaceSummary[]>('/workspaces'),
    ])
    health.value = healthResult
    workspaces.value = workspacesResult
    selection.syncRegistry(workspacesResult)
    await recoverSelections()
  } catch (cause) {
    error.value = message(cause, 'Could not prepare the getting-started journey.')
  } finally {
    busy.value = ''
  }
}

async function finishSettings() {
  if (busy.value) return
  busy.value = 'settings'
  try {
    await onboarding.dispatch({ action: 'review_settings' })
    await load()
    await nextTick()
    stepHeading.value?.focus()
  } catch (cause) {
    error.value = message(cause, 'Could not save your setup progress. Try again.')
  } finally {
    busy.value = ''
  }
}

async function selectExistingComponent() {
  if (!existingComponent.value || busy.value) return
  busy.value = 'component'
  try {
    await onboarding.dispatch({ action: 'use_existing_component', resourceId: existingComponent.value })
    previewed.value = undefined
    error.value = ''
  } catch (cause) {
    error.value = message(cause, 'Could not select the component.')
  } finally {
    busy.value = ''
  }
}

async function recoverSelections() {
  const intent = state.value
  if (!intent) return
  if (intent.workspaceId) {
    const registered = workspaces.value.find(item => item.id === intent.workspaceId && item.available)
    if (!registered) {
      if (intent.status !== 'completed') await act('reset')
      return
    }
    selection.select(intent.workspaceId)
    workspace.value = await inspectWorkspace(intent.workspaceId)
  }
  if (intent.siteId && workspace.value) {
    const site = workspace.value.sites.find(item => item.id === intent.siteId && compatibleSite(item))
    if (!site) {
      if (intent.status !== 'completed') await act('select_workspace', intent.workspaceId!)
      return
    }
    selectedSite.value = site
    await loadSiteResources()
  }
  if (state.value?.activeJobId) await reconnectJob(state.value.activeJobId)
}

async function loadSiteResources() {
  const base = siteBase()
  if (!base) return
  const component = state.value?.componentId
  const initialHost = previewHost.value
  const initialProcess = process.value
  const [registryResult, previewResult, processResult] = await Promise.allSettled([
    loadRegistry(),
    api.get<ComponentPreviewHost>(`${base}/components/preview-host`),
    api.get<ProcessSnapshot>(`${base}/processes/script%3Adev`),
    agent.open(state.value!.workspaceId!, state.value!.siteId!),
  ])
  if (closed || base !== siteBase() || !bootstrap.isLocal.value) return
  // The user can start either server while the initial component check is pending.
  if (previewHost.value === initialHost && previewResult.status === 'fulfilled') previewHost.value = previewResult.value
  if (process.value === initialProcess) {
    process.value = processResult.status === 'fulfilled' ? processResult.value : undefined
    pollProcess()
  }
  // Selecting the site again clears the preview and active job. Only a
  // fresh, ready registry for this selection can establish removal.
  if (registryResult.status === 'fulfilled') await reconcileComponent(registryResult.value, component)
}

async function reconcileComponent(result?: ComponentRegistryResponse, component?: string) {
  const saved = state.value
  if (result?.status !== 'ready' || !component || component !== saved?.componentId
    || !saved.siteId || saved.activeJobId || saved.status === 'completed') return
  if (!result.components.some(item => item.id === component)) await act('select_site', saved.siteId)
}

function compatibleSite(site: Site) {
  const modules = new Set(site.modules.map(item => item.toLowerCase()))
  return modules.has('content') && modules.has('auth') && Boolean(site.scripts.dev) && Boolean(site.scripts['registry:build'])
}

async function act(action: Parameters<typeof onboarding.dispatch>[0]['action'], resourceId?: string) {
  try {
    await onboarding.dispatch({ action, ...(resourceId ? { resourceId } : {}) })
    error.value = ''
  } catch (cause) {
    error.value = message(cause, 'The onboarding action could not be completed.')
    throw cause
  }
}

async function submitWorkspace(payload: WorkspaceFormValue) {
  if (busy.value || jobRunning.value || !bootstrap.isLocal.value) return
  busy.value = 'workspace'
  try {
    if (workspaceMode.value === 'register') {
      const created = await api.post<WorkspaceSummary>('/workspaces/register', payload)
      workspaces.value = await api.get<WorkspaceSummary[]>('/workspaces')
      await selectWorkspace(created.id)
    } else {
      lastInitializePayload.value = { ...payload }
      watchJob(await api.post<JobSnapshot>('/workspaces/initialize', payload))
    }
  } catch (cause) {
    error.value = message(cause, 'Workspace action failed.')
  } finally {
    busy.value = ''
  }
}

async function selectWorkspace(id: string) {
  if (state.value?.workspaceId && state.value.workspaceId !== id && !window.confirm('Changing workspace clears site and component progress. Continue?')) return
  await act('select_workspace', id)
  selection.syncRegistry(workspaces.value)
  selection.select(id)
  workspace.value = await inspectWorkspace(id)
  // The next step already has a workspace. The completed job and its
  // "Select the workspace" instruction remain available in Activity.
  if (activeJob.value?.type === 'workspace.initialize' && terminal(activeJob.value.status)) {
    activeJob.value = undefined
  }
  selectedSite.value = undefined
  existingComponent.value = ''
  registry.value = { status: 'missing', components: [], canRebuild: false }
}

async function submitSite(payload: SiteFormValue) {
  if (busy.value || jobRunning.value || !bootstrap.isLocal.value) return
  busy.value = 'site'
  try {
    watchJob(await api.post<JobSnapshot>(`/workspaces/${encodeURIComponent(state.value!.workspaceId!)}/sites`, payload))
  } catch (cause) {
    error.value = message(cause, 'Site provisioning failed.')
  } finally {
    busy.value = ''
  }
}

async function selectSite(site: Site) {
  if (state.value?.siteId && state.value.siteId !== site.id && !window.confirm('Changing site clears generated-component progress. Continue?')) return
  await act('select_site', site.id)
  selectedSite.value = site
  await loadSiteResources()
}

async function runInstall() {
  const base = siteBase()
  if (!base || busy.value || jobRunning.value || !bootstrap.isLocal.value) return
  busy.value = 'install'
  try {
    const result = await api.post<TaskRunResult>(`${base}/tasks/install/run`)
    if (result.job) watchJob(result.job)
  } catch (cause) { error.value = message(cause, 'Dependency installation failed to start.') }
  finally { busy.value = '' }
}

async function startDev() {
  const base = siteBase()
  if (!base || busy.value || jobRunning.value || startingDev.value || !selectedSite.value?.dependenciesInstalled || !bootstrap.isLocal.value) return
  busy.value = 'dev'
  error.value = ''
  try {
    const snapshot = await api.post<ProcessSnapshot>(`${base}/processes/script%3Adev/start`)
    if (closed || siteBase() !== base || !bootstrap.isLocal.value) return
    process.value = snapshot
    activity.trackProcess(snapshot)
    pollProcess()
  } catch (cause) { error.value = message(cause, 'The dev server failed to start.') }
  finally { busy.value = '' }
}

function homepageConfigured(site: Site) {
  if (closed || site.id !== selectedSite.value?.id) return
  selectedSite.value = site
  error.value = ''
}

async function finishSite() {
  if (busy.value || jobRunning.value || !devURL.value) return
  busy.value = 'finish'
  try { await act('finish_site') }
  catch { /* act displays the error and keeps the current step available. */ }
  finally { busy.value = '' }
}

function pollProcess() {
  if (processTimer) clearTimeout(processTimer)
  const current = process.value
  if (closed || current?.status !== 'running') return
  processTimer = setTimeout(async () => {
    if (current !== process.value) return
    try {
      const snapshot = await api.get<ProcessSnapshot>(`/processes/${encodeURIComponent(current.id)}`)
      if (closed || current !== process.value || !bootstrap.isLocal.value) return
      process.value = snapshot
      activity.trackProcess(snapshot)
    } catch {
      if (current !== process.value) return
      process.value = undefined
    }
    pollProcess()
  }, 1000)
}

function watchJob(job: JobSnapshot) {
  jobRead++
  reconnecting.value = false
  error.value = ''
  activeJob.value = job
  activity.trackJob(job)
  // The job still runs if saving the resume marker fails.
  void act('track_job', job.id).then(pollJob, pollJob)
}

async function cancelJob(id: string) {
  if (!bootstrap.isLocal.value || reconnecting.value || cancelling.value || !jobRunning.value || activeJob.value?.id !== id) return
  cancelling.value = true
  jobRead++
  if (jobTimer) clearTimeout(jobTimer)
  try {
    const updated = await api.post<JobSnapshot>(`/jobs/${encodeURIComponent(id)}/cancel`)
    if (!closed && activeJob.value?.id === id) {
      activeJob.value = updated
      activity.trackJob(updated)
    }
  } catch (cause) {
    error.value = message(cause, 'Could not cancel this job.')
  } finally {
    cancelling.value = false
    pollJob()
  }
}

async function reconnectJob(id: string) {
  if (closed || cancelling.value || !bootstrap.isLocal.value) return
  const read = ++jobRead
  try {
    const job = await api.get<JobSnapshot>(`/jobs/${encodeURIComponent(id)}`)
    if (closed || read !== jobRead) return
    reconnecting.value = false
    activeJob.value = job
    activity.trackJob(job)
    // The launcher stores the exact initialization target as its workspace
    // lock. Recover it after reload without persisting form data or logins.
    if (!lastInitializePayload.value && job.type === 'workspace.initialize' && job.workspaceId && isAbsolutePath(job.workspaceId)) {
      lastInitializePayload.value = { root: job.workspaceId, name: '' }
      recoveredRoot.value = job.workspaceId
    }
    pollJob()
  } catch (cause) {
    if (closed || read !== jobRead || !bootstrap.isLocal.value) return
    if (cause instanceof ApiClientError && cause.code === 'not_found') {
      activeJob.value = undefined
      try {
        await refreshInventory()
        if (state.value?.activeJobId === id) await act('clear_job')
        reconnecting.value = false
        error.value = 'Job history is no longer available. Check the workspace for existing files before trying again.'
        return
      } catch {
        // Retry the read and inventory check, never the creation request.
      }
    }
    reconnecting.value = true
    if (!closed && read === jobRead) jobTimer = setTimeout(() => reconnectJob(id), 1800)
  }
}

function pollJob() {
  if (jobTimer) clearTimeout(jobTimer)
  if (closed || cancelling.value || !activeJob.value) return
  const job = activeJob.value
  if (terminal(job.status)) {
    void finishJob(job)
    return
  }
  jobTimer = setTimeout(() => reconnectJob(job.id), 700)
}

async function finishJob(job: JobSnapshot) {
  if (finishing.value || closed || !bootstrap.isLocal.value || activeJob.value?.id !== job.id) return
  finishing.value = true
  try {
    if (job.status === 'succeeded' || workspaceCreated(job) || editorSetupPending(job)) {
      try {
        await refreshInventory(job)
      } catch (cause) {
        // Retry only the inventory reads. Keep installation and provisioning
        // disabled until the completed job is reflected in the local state.
        if (cause instanceof ApiClientError && cause.code === 'unavailable' && !closed) {
          reconnecting.value = true
          jobTimer = setTimeout(() => finishJob(job), 1800)
          return
        }
        throw cause
      }
      if (closed || activeJob.value?.id !== job.id || !bootstrap.isLocal.value) return
      reconnecting.value = false
      if (job.type === 'site.create' && job.siteId && job.workspaceId === state.value?.workspaceId) {
        const site = workspace.value?.sites.find(item => item.id === job.siteId)
        if (site && compatibleSite(site)) await selectSite(site)
      } else if (shouldRefreshComponents(job, state.value?.workspaceId, selectedSite.value?.id)) {
        try {
          await loadRegistry()
        } catch {
          // The component check has its own retry. Always finish the successful install.
        }
      }
    }
    if (closed || activeJob.value?.id !== job.id || !bootstrap.isLocal.value) return
    if (state.value?.activeJobId === job.id) await act('clear_job')
    if (job.status === 'failed') {
      await nextTick()
      jobFailure.value?.focus()
    }
  } catch (cause) {
    reconnecting.value = false
    error.value = message(cause, 'Could not refresh the workspace after this job.')
  } finally {
    finishing.value = false
  }
}

async function refreshInventory(job?: JobSnapshot) {
  if (job?.type.startsWith('dependency.install.')) {
    health.value = await api.get<SystemHealth>('/system/health')
    return
  }
  workspaces.value = await api.get<WorkspaceSummary[]>('/workspaces')
  selection.syncRegistry(workspaces.value)
  if (!state.value?.workspaceId) return
  selection.select(state.value.workspaceId)
  workspace.value = await inspectWorkspace(state.value.workspaceId)
  if (selectedSite.value) selectedSite.value = workspace.value.sites.find(item => item.id === selectedSite.value?.id)
}

async function repair(component: string) {
  if (!bootstrap.isLocal.value || busy.value || jobRunning.value) return
  error.value = ''
  busy.value = component
  try { watchJob(await api.post<JobSnapshot>(`/system/dependencies/${encodeURIComponent(component)}/install`)) }
  catch (cause) { error.value = message(cause, 'Repair failed to start.') }
  finally { busy.value = '' }
}

async function loadRegistry() {
  const base = siteBase()
  if (!base) return
  // A slow site-selection read can arrive after the postinstall registry.
  const read = ++registryRead
  const current = () => !closed && read === registryRead && base === siteBase() && bootstrap.isLocal.value
  try {
    const result = await api.get<ComponentRegistryResponse>(`${base}/components`)
    if (!current()) return
    registry.value = result
    registryReadFailed.value = false
    return result
  } catch (cause) {
    if (!current()) return
    registryReadFailed.value = true
    throw cause
  }
}

async function retryRegistry() {
  if (busy.value || !bootstrap.isLocal.value) return
  busy.value = 'registry'
  const component = state.value?.componentId
  try {
    await reconcileComponent(await loadRegistry(), component)
  } catch {
    // The failed read or onboarding action already has an inline retry/error.
  } finally {
    busy.value = ''
  }
}

async function startPreviewHost() {
  const base = siteBase()
  if (!base) return
  busy.value = 'preview'
  try {
    previewHost.value = await api.post<ComponentPreviewHost>(`${base}/components/preview-host/start`)
    pollPreviewHost()
  } catch (cause) { error.value = message(cause, 'Preview host failed to start.') }
  finally { busy.value = '' }
}

function pollPreviewHost() {
  if (previewTimer) clearTimeout(previewTimer)
  if (previewHost.value.status !== 'starting') return
  previewTimer = setTimeout(async () => {
    const base = siteBase()
    if (base) previewHost.value = await api.get<ComponentPreviewHost>(`${base}/components/preview-host`)
    pollPreviewHost()
  }, 600)
}

function openPreview(component: ContentComponent) {
  if (previewHost.value.status !== 'ready' || component.id !== state.value?.componentId) return
  previewed.value = component
  previewComponent.value = component
}

async function confirmPreview() {
  if (!previewOpenedThisSession.value) return
  await act('confirm_preview')
}

function openBuilder() {
  if (!handoffURL.value) return
  const opened = window.open(handoffURL.value, '_blank', 'noopener,noreferrer')
  if (opened) opened.opener = null
}

async function confirmPlacement() {
  if (!placementChecked.value) return
  await act('confirm_placement')
}

async function pause() {
  return pauseAndOpen('/')
}

async function pauseAndOpen(path: string) {
  if (busy.value) return
  busy.value = 'pause'
  try {
    await onboarding.dispatch({ action: 'pause' })
    await navigateTo(path)
  } catch (cause) {
    error.value = message(cause, 'Could not pause setup. Try again.')
  } finally {
    busy.value = ''
  }
}

async function reset() {
  if (!window.confirm('Start another journey? This resets onboarding progress only.')) return
  await act('reset')
  jobRead++
  if (jobTimer) clearTimeout(jobTimer)
  reconnecting.value = false
  workspace.value = undefined
  activeJob.value = undefined
  recoveredRoot.value = ''
  lastInitializePayload.value = undefined
  selectedSite.value = undefined
  process.value = undefined
  registry.value = { status: 'missing', components: [], canRebuild: false }
  placementChecked.value = false
  previewed.value = undefined
  await load()
}

function moveWorkspaceTab(event: KeyboardEvent) {
  if (event.key === 'Home') workspaceMode.value = 'initialize'
  else if (event.key === 'End') workspaceMode.value = 'register'
  else if (event.key === 'ArrowLeft' || event.key === 'ArrowRight') {
    workspaceMode.value = workspaceMode.value === 'initialize' ? 'register' : 'initialize'
  } else return
  event.preventDefault()
  document.getElementById(`workspace-tab-${workspaceMode.value}`)?.focus()
}

async function registerPartialInitialization() {
  const payload = lastInitializePayload.value
  if (!payload) return
  workspaceMode.value = 'register'
  busy.value = 'workspace'
  try {
    const created = await api.post<WorkspaceSummary>('/workspaces/register', { root: payload.root, name: payload.name })
    await selectWorkspace(created.id)
  } catch (cause) { error.value = message(cause, 'The partial workspace could not be registered.') }
  finally { busy.value = '' }
}

async function changeWorkspaceSelection() {
  if (!state.value?.workspaceId || !window.confirm('Change workspace selection? Site, component, preview, and placement progress will be cleared.')) return
  await act('select_workspace', state.value.workspaceId)
  selectedSite.value = undefined
  process.value = undefined
  registry.value = { status: 'missing', components: [], canRebuild: false }
}

function siteBase() {
  return state.value?.workspaceId && state.value.siteId
    ? `/workspaces/${encodeURIComponent(state.value.workspaceId)}/sites/${encodeURIComponent(state.value.siteId)}`
    : ''
}

function terminal(status: JobSnapshot['status']) { return ['succeeded', 'failed', 'cancelled'].includes(status) }
function message(cause: unknown, fallback: string) { return cause instanceof Error ? cause.message : fallback }
</script>

<template>
  <section v-if="!state || (!bootstrap.isLocal.value && !(configuring && bootstrap.localSessionLost.value))" class="page-sheet">
    <p v-if="bootstrap.error.value || bootstrap.localSessionLost.value || error" class="notice notice--error" role="alert">
      Could not open local setup. Check your connection or open a fresh launch link.
      <button class="compact-button" type="button" @click="bootstrap.load(true).then(() => load())">Try again</button>
    </p>
    <p v-else-if="bootstrap.state.value && !bootstrap.isLocal.value">Getting Started is available in the local CouchFusion workbench.</p>
    <p v-else role="status">Loading local setup…</p>
  </section>
  <section v-else-if="configuring">
    <p v-if="error" class="notice notice--error" role="alert">{{ error }}</p>
    <ConfigSettings setup-mode :busy="Boolean(busy)" @continue="finishSettings" @pause="pause" />
  </section>
  <section v-else-if="busy === 'load' || busy === 'settings'" class="page-sheet" aria-busy="true">
    <p role="status">Checking local tools and saved progress…</p>
  </section>
  <section v-else class="page-sheet onboarding-page">
    <header class="onboarding-header">
      <div><h1>Getting started</h1><p>Connect a workspace, set up a site and open it in Content Builder.</p></div>
      <div class="button-row">
        <NuxtLink class="compact-button" to="/settings">System settings</NuxtLink>
        <button v-if="state?.status === 'active' || state?.status === 'not_started'" class="compact-button" type="button" @click="pause">Pause</button>
        <button v-if="state?.status === 'completed'" class="compact-button" type="button" @click="reset">Start another journey</button>
      </div>
    </header>

    <p class="sr-only" aria-live="polite">{{ announcement }}</p>
    <p v-if="error || onboarding.error.value" class="notice notice--error" role="alert">{{ error || onboarding.error.value }}</p>

    <div class="onboarding-layout" :class="{ 'choosing-homepage': currentStep === 5 && homepage }">
      <nav class="milestone-rail" aria-label="Getting started milestones">
        <ol>
          <li v-for="(item, index) in milestones" :key="item[0]" :class="{ 'is-complete': index + 1 < currentStep || state?.status === 'completed', 'is-current': index + 1 === currentStep && state?.status !== 'completed' }" :aria-current="index + 1 === currentStep && state?.status !== 'completed' ? 'step' : undefined">
            <button type="button" :disabled="index + 1 > currentStep && state?.status !== 'completed'" :aria-pressed="inspectedStep === index + 1" @click="inspectedStep = index + 1">
              <span>{{ String(index + 1).padStart(2, '0') }}</span>
              <div><strong>{{ item[0] }}</strong><small>{{ item[1] }}</small></div>
              <b aria-hidden="true"><svg width="16" height="16" viewBox="0 0 16 16" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round">
                <path :d="index + 1 < currentStep || state?.status === 'completed' ? 'M2 8l4 4 8-8' : 'M3 8h10'" />
              </svg></b>
            </button>
          </li>
        </ol>
        <p class="milestone-mobile-summary">Step {{ currentStep }} of 6 · {{ currentMilestone[0] }}</p>
      </nav>

      <section class="runway-action" aria-labelledby="current-milestone">
        <header><p class="eyebrow">Current milestone · {{ currentStep }}/6</p><h2 id="current-milestone" ref="stepHeading" tabindex="-1">{{ currentMilestone[0] }}</h2><p>{{ currentMilestone[1] }}</p></header>
        <RunningSite v-if="devURL" :origin="devURL"
          :builder-url="siteValid && (homepage || currentStep !== 6 || state?.status === 'completed') ? handoffURL : ''" />
        <p v-if="activeJob?.status === 'failed' && activeJob.error" ref="jobFailure" class="notice notice--error" role="alert" tabindex="-1">{{ activeJob.error.message }}</p>
        <p v-if="reconnecting && !activeJob" class="notice" role="status">Reconnecting to your job. You don’t need to submit again.</p>
        <JobStatus v-if="activeJob && !setupJobComplete" :job="activeJob" :workspace-name="workspaces.find(item => item.id === activeJob?.workspaceId)?.name"
          :reconnecting="reconnecting" :cancelling="cancelling" :local-actions="bootstrap.isLocal.value" @cancel="cancelJob" />

        <section v-if="currentStep === 1" class="runway-section">
          <div v-if="health" class="health-grid">
            <HealthCard name="Git" component="git" :health="health.git" :install-state="installState('git')" repairable :busy="Boolean(busy) || jobRunning" @repair="repair" />
            <HealthCard :key="runtime" :name="runtimeLabels[runtime]" :component="runtime" :health="health[runtime]"
              :install-state="installState(runtime)" repairable :busy="Boolean(busy) || jobRunning" @repair="repair" />
            <HealthCard name="CouchDB" component="couchdb" :health="health.couchdb" :install-state="installState('couchdb')" repairable :busy="Boolean(busy) || jobRunning" @repair="repair" />
          </div>
          <button class="compact-button" type="button" :disabled="Boolean(busy) || jobRunning" @click="load">Run checks again</button>
          <details v-if="health?.agent" class="optional-tool">
            <summary>Coding tools (optional)</summary>
            <p class="runway-note">You can preview an existing component without connecting a coding tool.</p>
            <AgentHealthCard :readiness="health.agent" />
          </details>
        </section>

        <section v-else-if="currentStep === 2" class="runway-section">
          <div class="runway-tabs" role="tablist" aria-label="Workspace connection method" @keydown="moveWorkspaceTab">
            <button v-for="method in workspaceMethods" :id="`workspace-tab-${method.id}`" :key="method.id"
              type="button" role="tab" aria-controls="workspace-form" :aria-selected="workspaceMode === method.id"
              :tabindex="workspaceMode === method.id ? 0 : -1" @click="workspaceMode = method.id">{{ method.label }}</button>
          </div>
          <div id="workspace-form" role="tabpanel" :aria-labelledby="`workspace-tab-${workspaceMode}`" class="embedded-form">
            <WorkspaceForm v-if="globalConfig || workspaceMode === 'register'" :mode="workspaceMode"
              :key="recoveredRoot" :busy="busy === 'workspace' || jobRunning" :default-root="recoveredRoot || globalConfig?.workspace.defaultRoot"
              :default-branch="globalConfig?.repos.init?.branch" @submit="submitWorkspace" />
            <p v-else-if="globalSettings.error.value" role="alert">{{ globalSettings.error.value }}
              <button type="button" class="compact-button" @click="globalSettings.load()">Reload settings</button>
            </p>
            <p v-else role="status">Loading workspace defaults…</p>
          </div>
          <button v-if="activeJob && workspaceCreated(activeJob) && activeJob.status === 'failed' && lastInitializePayload" class="compact-button" type="button" :disabled="Boolean(busy) || jobRunning" @click="registerPartialInitialization">Register this exact path</button>
          <div v-if="workspaces.length" class="selection-list"><h3>Or select a registered workspace</h3><button v-for="item in workspaces" :key="item.id" type="button" :disabled="Boolean(busy) || jobRunning || !item.available" @click="selectWorkspace(item.id)"><strong>{{ item.name }}</strong><code>{{ item.root }}</code><span>{{ item.available ? 'Select →' : item.problem || 'Unavailable' }}</span></button></div>
        </section>

        <section v-else-if="currentStep === 3" class="runway-section">
          <div v-if="workspace?.sites.some(compatibleSite)" class="selection-list"><h3>Select a compatible site</h3><button v-for="item in workspace.sites.filter(compatibleSite)" :key="item.id" type="button" @click="selectSite(item)"><strong>{{ item.name }}</strong><span>Content + Auth · Select →</span></button></div>
          <div v-if="localConfig" class="embedded-form">
            <SiteProvisionForm :busy="busy === 'site' || jobRunning" :required-modules="['content', 'auth']" :modules="Object.keys(localConfig.modules)"
              :default-runtime="defaultRuntime" :starter-url="localConfig.repos.new?.url"
              :default-modules="localConfig.prompts.defaultLayerSelection" :default-branch="localConfig.repos.new?.branch" @submit="submitSite" />
          </div>
          <p v-else-if="localSettings.error.value" role="alert">{{ localSettings.error.value }}
            <button type="button" class="compact-button" @click="localSettings.load()">Reload configuration</button>
          </p>
          <p v-else role="status">Loading site defaults…</p>
        </section>

        <section v-else-if="currentStep === 4" class="runway-section">
          <div class="run-local-card">
            <div>
              <h3>{{ selectedSite?.name }}</h3>
              <p role="status">{{ runtimeLabels[runtime] }} ·
                <span v-if="startingDev">Starting dev server…</span>
                <span v-else-if="installingSite">Installing dependencies…</span>
                <span v-else>{{ selectedSite?.dependenciesInstalled ? 'Dependencies installed' : 'Install required' }}</span>
              </p>
            </div>
            <div class="button-row">
              <button v-if="!selectedSite?.dependenciesInstalled" class="compact-button compact-button--primary" type="button"
                :disabled="Boolean(busy) || jobRunning || startingDev" @click="runInstall">Run install</button>
              <button v-if="!homepage" class="compact-button" :class="{ 'compact-button--primary': selectedSite?.dependenciesInstalled }" type="button"
                :disabled="Boolean(busy) || jobRunning || !selectedSite?.dependenciesInstalled || startingDev" @click="startDev">Start dev server</button>
            </div>
          </div>
          <p v-if="process?.status === 'failed' || process?.status === 'exited'" class="notice notice--error" role="alert">
            {{ process.error?.message || 'The dev server exited. Check Activity for details and try again.' }}
          </p>
        </section>

        <section v-else-if="currentStep === 5 && homepage" class="runway-section">
          <HomepageChooser :key="siteBase()" :site-path="siteBase()" :choices="homepage.choices ?? []"
            :busy="Boolean(busy) || jobRunning" @configured="homepageConfigured" />
          <div v-if="!jobRunning && (registryReadFailed || registry.status !== 'ready')" class="runway-note">
            <p>The component registry is unavailable. Run install again to prepare the templates.</p>
            <button type="button" class="compact-button" :disabled="Boolean(busy)" @click="runInstall">Retry install</button>
          </div>
        </section>

        <section v-else-if="currentStep === 5" class="runway-section">
          <div v-if="registryReadFailed" class="notice notice--error" role="alert">
            <p>Couldn’t load the component list. Your saved progress is unchanged.</p>
            <button type="button" class="compact-button" :disabled="Boolean(busy)" @click="retryRegistry">Retry component check</button>
          </div>
          <form v-else-if="registry.status === 'ready' && registry.components.length" class="existing-component" @submit.prevent="selectExistingComponent">
            <label for="existing-component">Preview an existing component</label>
            <select id="existing-component" v-model="existingComponent">
              <option value="">Choose a component</option>
              <option v-for="component in registry.components" :key="component.id" :value="component.id">{{ component.label }}</option>
            </select>
            <button class="compact-button" type="submit" :disabled="!existingComponent || Boolean(busy || requestedGeneration) || agent.busy.value">Use this component</button>
          </form>
          <div v-else-if="!agent.readiness.value?.available" class="runway-section">
            <p class="runway-note">Your site is running. You can continue to the site now and resume setup later. To preview a component here, add one to the site and rebuild its registry.</p>
            <div class="button-row">
              <button class="compact-button compact-button--primary" type="button" :disabled="Boolean(busy)" @click="pauseAndOpen(siteBase())">Continue to site</button>
              <button class="compact-button" type="button" :disabled="Boolean(busy)" @click="retryRegistry">Refresh components</button>
            </div>
          </div>
          <ComponentGenerator :readiness="agent.readiness.value || health?.agent!" :conversations="agent.conversations.value as AgentConversation[]" :conversation="agent.conversation.value as AgentConversation | undefined" :busy="agent.busy.value || Boolean(busy)" :error="agent.error.value || ''" @create="generate" @connect-database="agent.connectDatabase" @open="id => agent.open(state!.workspaceId!, state!.siteId!, id)" @follow-up="prompt => generate(prompt, true)" @answer="agent.answer" @approve="agent.approve" @consent="agent.consent" @interrupt="agent.interrupt" />
          <div v-if="generatedComponent" class="preview-control">
            <div><h3>Preview component</h3><p>Start the preview host to inspect this component in your site.</p></div>
            <button class="compact-button" type="button" :disabled="busy === 'preview' || previewHost.status === 'ready' || previewHost.status === 'starting'" @click="startPreviewHost">{{ previewHost.status === 'starting' ? 'Starting…' : previewHost.status === 'ready' ? 'Preview host ready' : 'Start preview host' }}</button>
          </div>
          <div v-if="generatedComponent" class="generated-component"><strong>{{ generatedComponent.label }}</strong><code>{{ generatedComponent.id }}</code><div class="button-row"><button class="compact-button compact-button--primary" type="button" :disabled="previewHost.status !== 'ready'" @click="openPreview(generatedComponent)">Open fullscreen preview</button><button class="compact-button" type="button" :disabled="!previewOpenedThisSession" @click="confirmPreview">Confirm preview</button></div></div>
        </section>

        <section v-else class="runway-section">
          <template v-if="homepage && state?.status !== 'completed'">
            <div class="builder-handoff">
              <h3>{{ homepage.name }}</h3>
              <p v-if="homepage.template === 'empty'">Your site has no sample pages. Open Content Builder and create a page at / to replace the public “Page not found” screen.</p>
              <p v-else>On first start, an unused database gets an editable Home page. Open it in Builder to change a photo, update the sample email or try the prompts in Make it yours.</p>
              <p>Sign in with your editor account. If you skipped that step, <NuxtLink :to="siteBase()">set up your editor in the site workbench</NuxtLink>.</p>
            </div>
            <button v-if="!devURL" class="compact-button compact-button--primary" type="button"
              :disabled="Boolean(busy) || jobRunning || startingDev" @click="startDev">{{ startingDev ? 'Starting dev server…' : 'Start dev server' }}</button>
            <button v-else class="action-button action-button--primary" type="button"
              :disabled="Boolean(busy) || jobRunning" @click="finishSite">Complete getting started</button>
            <p v-if="process?.status === 'failed' || process?.status === 'exited'" class="notice notice--error" role="alert">
              {{ process.error?.message || 'The dev server exited. Check Activity for details and try again.' }}
            </p>
          </template>
          <template v-else-if="state?.status !== 'completed'">
            <div class="builder-handoff">
              <h3>{{ generatedComponent?.label || state?.componentId }}</h3>
              <ol>
                <li>Open the homepage in Content Builder.</li>
                <li>Edit this component or add it if it’s missing.</li>
                <li>Save the page and check the live preview.</li>
              </ol>
              <p>Sign in with your editor username and password. If you skipped setup, choose
                <NuxtLink :to="siteBase()">Set up editor in the site workbench</NuxtLink>.</p>
              <button class="compact-button compact-button--primary" type="button" :disabled="!handoffURL" @click="openBuilder">Open Content Builder ↗</button>
            </div>
            <label class="placement-confirm"><input v-model="placementChecked" type="checkbox"> I saved the homepage and verified it in the live preview.</label><button class="action-button action-button--primary" type="button" :disabled="!placementChecked" @click="confirmPlacement">Complete getting started</button>
          </template>
          <div v-else class="completion-summary">
            <span aria-hidden="true">✓</span>
            <p class="eyebrow">Journey completed</p>
            <h3>{{ devURL ? 'Your first website is running.' : 'Your site is set up.' }}</h3>
            <p v-if="homepage">You chose {{ homepage.name }}. Open Content Builder from the running site to edit your pages.</p>
            <p v-else-if="!devURL">Start the dev server in the site workbench to view your homepage again.</p>
            <p v-else>{{ generatedComponent?.label || state.componentId }} was previewed and manually verified in Content Builder.</p>
            <p v-if="selectedSite?.splitBuilds">In Operations, use <code>build:public</code> for visitors and <code>build:admin</code> for your private admin URL. Development includes both.</p>
            <div class="button-row">
              <NuxtLink class="compact-button compact-button--primary" :to="`/workspaces/${state.workspaceId}/sites/${state.siteId}`">Open site workbench</NuxtLink>
              <button class="compact-button" type="button" @click="reset">Start another journey</button>
            </div>
          </div>
        </section>
      </section>

      <aside class="runway-evidence" aria-label="Journey evidence and recovery">
        <header><p class="eyebrow">Evidence / recovery</p><strong>{{ state?.status?.replace('_', ' ') || 'loading' }}</strong></header>
        <p class="inspected-milestone"><strong>{{ String(inspectedStep).padStart(2, '0') }} · {{ milestones[inspectedStep - 1]![0] }}</strong><span>{{ milestones[inspectedStep - 1]![1] }}</span></p>
        <dl><div><dt>Workspace</dt><dd>{{ workspace?.name || 'Not selected' }}</dd></div><div><dt>Site</dt><dd>{{ selectedSite?.name || 'Not selected' }}</dd></div><div><dt>Dev URL</dt><dd>{{ devURL || 'Not running' }}</dd></div>
          <div v-if="homepage"><dt>Homepage</dt><dd>{{ homepage.name || 'Not selected' }}</dd></div>
          <div v-else><dt>Component</dt><dd>{{ generatedComponent?.label || state?.componentId || 'Not selected' }}</dd></div>
          <div v-if="selectedSite?.splitBuilds"><dt>Builds</dt><dd>Public + private admin</dd></div>
        </dl>
        <LogViewer v-if="activeJob && !(process && setupJobComplete)" :key="activeJob.id" :events="activeJob.events" :connected="!reconnecting" :complete="terminal(activeJob.status)" />
        <template v-else-if="process"><p class="notice">Dev process: {{ process.status }}</p><LogViewer :events="process.events" :connected="process.status === 'running'" /></template>
        <button v-if="state?.workspaceId && currentStep > 2 && state.status !== 'completed'" class="evidence-change" type="button" @click="changeWorkspaceSelection">Change selection from workspace</button>
      </aside>
    </div>

    <ComponentPreviewOverlay v-if="previewComponent" :open="true" :component="previewComponent" :preview-host="previewHost" @close="previewComponent = undefined" @restart-host="startPreviewHost" />
  </section>
</template>

<style scoped>
@container (min-width: 52.5rem) {
  .choosing-homepage .milestone-rail { grid-row: span 2; }
  .choosing-homepage :is(.runway-action, .runway-evidence) { grid-column: 2 / -1; }
  .choosing-homepage .runway-evidence dl { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); gap: 1rem; }
}
.runway-section .health-grid { grid-template-columns: minmax(0, 1fr); gap: 0; }
.optional-tool summary { padding-block: .6rem; font-weight: 600; cursor: pointer; }
.optional-tool .runway-note { margin: .5rem 0 1rem; }
</style>
