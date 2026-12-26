<script setup lang="ts">
import { siteRuntimeLabel } from '../../../../utils/configuration'
import { computed, nextTick, onBeforeUnmount, onMounted, ref, watch } from 'vue'
import LogViewer from '../../../../components/activity/LogViewer.vue'
import HomepageChooser from '../../../../components/provision/HomepageChooser.vue'
import ComponentGenerator from '../../../../components/sites/ComponentGenerator.vue'
import ComponentRegistryPanel from '../../../../components/sites/ComponentRegistryPanel.vue'
import ComponentPreviewOverlay from '../../../../components/sites/ComponentPreviewOverlay.vue'
import TaskList from '../../../../components/sites/TaskList.vue'
import RunningSite from '../../../../components/sites/RunningSite.vue'
import SiteEditorSetup from '../../../../components/sites/SiteEditorSetup.vue'
import { builderURL, sitePreview, validatedDevURL } from '../../../../composables/useOnboarding'
import { supportsEditor } from '../../../../composables/useEditorAccount'
import ProductionPanel from '../../../../components/prod/ProductionPanel.vue'
import DevSessionCard from '../../../../components/sites/DevSessionCard.vue'
import { modelLabel } from '../../../../composables/useLlmRequest'
import { useAgentConversation } from '../../../../composables/useAgentConversation'
import { LOCAL_SIGN_IN_HINT } from '../../../../composables/useApi'
import { shouldRefreshComponents } from '../../../../utils/job'
import type {
  ActivityEvent,
  AgentConversation,
  AgentReadiness,
  ComponentRegistryResponse,
  ComponentPreviewHost,
  ContentComponent,
  DevSessionView,
  ProdView,
  JobSnapshot,
  ProcessSnapshot,
  Site,
  Task,
  TaskRunResult,
} from '../../../../types/api'

definePageMeta({ middleware: 'workspace', key: route => route.path })

const route = useRoute()
const api = useApi()
const bootstrap = useBootstrap()
/** The managed control plane (VPS) has no curated tasks, preview host or local agent conversations. */
const isManaged = computed(() => bootstrap.isManaged.value)
const devView = ref<DevSessionView>()
const prodView = ref<ProdView>()
/** Dev slot origin as this browser reaches it (tailnet or SSH tunnel). */
const devSiteUrl = computed(() => devView.value?.url?.replace(/\/+$/, '') || '')
const hub = useActivity()
const activity = useActivityStore()
const agent = useAgentConversation()
const agentReadinessState = agent.readiness
const agentConversations = agent.conversations
const agentConversation = agent.conversation
const agentBusy = agent.busy
const agentError = agent.error
const workspaceId = computed(() => String(route.params.workspaceId))
const siteId = computed(() => String(route.params.siteId))
const base = computed(() => `/workspaces/${encodeURIComponent(workspaceId.value)}/sites/${encodeURIComponent(siteId.value)}`)
const site = ref<Site>()
const tasks = ref<Task[]>([])
const registry = ref<ComponentRegistryResponse>({ status: 'missing', components: [], canRebuild: false })
const previewHost = ref<ComponentPreviewHost>({ status: 'stopped' })
const activeJob = ref<JobSnapshot>()
const processes = ref<Record<string, ProcessSnapshot>>({})
const selectedProcess = ref('')
const activeProcess = computed(() => processes.value[selectedProcess.value])
const preview = computed(() => site.value?.splitBuilds ? sitePreview(activeProcess.value) : undefined)
const localSiteURL = computed(() => preview.value?.origin || validatedDevURL(activeProcess.value))
const connected = ref(true)
const busyTask = ref('')
const pendingTask = computed(() => activeJob.value && !terminalJob(activeJob.value.status) ? activeJob.value.taskId || '' : '')
const awaitingHomepage = computed(() => site.value?.homepage?.template === 'pending')
const installRunning = computed(() => activeJob.value?.taskId === 'install' && !terminalJob(activeJob.value.status))
const homepageNotice = ref<HTMLElement>()
const rebuilding = ref(false)
const openingId = ref('')
const error = ref('')
const registryError = ref('')
const previewBusy = ref(false)
const previewingComponent = ref<ContentComponent>()
const previewReturnFocus = ref<HTMLElement>()
const registryPanel = ref<{ $el: HTMLElement }>()
let unsubscribe: (() => void) | undefined
const processSubscriptions = new Map<string, () => void>()
let closed = false
let previewPoll: ReturnType<typeof setTimeout> | undefined
let highlightTimer: ReturnType<typeof setTimeout> | undefined

const agentReadiness = computed<AgentReadiness>(() => agentReadinessState.value || {
  status: 'restarting', available: false, problem: 'Agent readiness is loading.',
})
const agentConversationsView = computed<AgentConversation[]>(() => agentConversations.value as unknown as AgentConversation[])
const agentConversationView = computed<AgentConversation | undefined>(() => agentConversation.value as AgentConversation | undefined)

onMounted(load)
function disconnectLocalActivity() {
  closed = true
  unsubscribe?.()
  unsubscribe = undefined
  for (const unsubscribe of processSubscriptions.values()) unsubscribe()
  processSubscriptions.clear()
  if (previewPoll) clearTimeout(previewPoll)
  if (highlightTimer) clearTimeout(highlightTimer)
  agent.close()
}
onBeforeUnmount(disconnectLocalActivity)
watch(() => bootstrap.isLocal?.value, (local, previous) => {
  if (local || !previous) return
  previewingComponent.value = undefined
  disconnectLocalActivity()
  error.value = LOCAL_SIGN_IN_HINT
})

watch(() => ({
  id: agentConversation.value?.id,
  state: agentConversation.value?.registry.state,
  componentId: agentConversation.value?.generatedComponentId || agentConversation.value?.registry.generatedComponentId,
}), async (current, previous) => {
  if (!current.id || current.id !== previous?.id || current.state !== 'succeeded' || previous.state === 'succeeded') return
  await loadComponents()
  if (current.componentId) await highlightGeneratedComponent(current.componentId)
})

async function load() {
  error.value = ''
  registryError.value = ''
  await bootstrap.load()
  if (isManaged.value) {
    const [siteResult, registryResult, devResult, prodResult] = await Promise.allSettled([
      api.get<Site>(base.value),
      api.get<ComponentRegistryResponse>(`${base.value}/components`),
      bootstrap.has('dev-sessions') ? api.get<DevSessionView>(`${base.value}/dev`) : Promise.resolve(undefined),
      bootstrap.has('prod-releases') ? api.get<ProdView>(`${base.value}/prod`) : Promise.resolve(undefined),
    ])
    if (prodResult.status === 'fulfilled' && prodResult.value) prodView.value = prodResult.value
    if (siteResult.status === 'fulfilled') site.value = siteResult.value
    else error.value = message(siteResult.reason, 'Could not inspect site.')
    if (registryResult.status === 'fulfilled') registry.value = registryResult.value
    else registryError.value = message(registryResult.reason, 'Could not inspect local content components.')
    if (devResult.status === 'fulfilled') devView.value = devResult.value
    return
  }
  if (!bootstrap.isLocal.value) {
    error.value = bootstrap.error.value || 'Could not verify access to local site tools. Open a fresh launch link.'
    return
  }
  const [siteResult, taskResult, registryResult, previewResult, devResult] = await Promise.allSettled([
    api.get<Site>(base.value),
    api.get<Task[]>(`${base.value}/tasks`),
    api.get<ComponentRegistryResponse>(`${base.value}/components`),
    api.get<ComponentPreviewHost>(`${base.value}/components/preview-host`),
    api.get<ProcessSnapshot>(`${base.value}/processes/script%3Adev`),
    agent.open(workspaceId.value, siteId.value),
  ])
  if (closed) return
  if (devResult.status === 'fulfilled' && devResult.value?.taskId === 'script:dev' && devResult.value.status === 'running') {
    watchProcess(devResult.value)
  }
  if (siteResult.status === 'fulfilled') site.value = siteResult.value
  else error.value = message(siteResult.reason, 'Could not inspect site.')
  if (taskResult.status === 'fulfilled') tasks.value = taskResult.value
  else error.value = message(taskResult.reason, 'Could not load curated tasks.')
  if (site.value?.splitBuilds) {
    // Both targets can run alongside dev. Reconnect without displacing the
    // current listener or losing access to its Stop and Restart controls.
    for (const task of tasks.value.filter(task => task.kind === 'preview' && task.id !== 'script:preview')) {
      void api.get<ProcessSnapshot>(`${base.value}/processes/${encodeURIComponent(task.id)}`).then(snapshot => {
        if (snapshot?.taskId === task.id && !processes.value[task.id]) watchProcess(snapshot, !selectedProcess.value)
      }).catch(() => { /* An inactive preview has no process. */ })
    }
  }
  if (registryResult.status === 'fulfilled') registry.value = registryResult.value
  else registryError.value = message(registryResult.reason, 'Could not inspect local content components.')
  if (previewResult.status === 'fulfilled') {
    previewHost.value = previewResult.value
    schedulePreviewPoll()
  } else {
    previewHost.value = { status: 'failed', problem: message(previewResult.reason, 'Could not inspect the preview host.') }
  }
}

async function createAgentConversation(prompt: string) {
  if (bootstrap.isLocal.value) await agent.create(prompt).catch(() => undefined)
}

async function followUp(prompt: string) {
  if (bootstrap.isLocal.value) await agent.followUp(prompt).catch(() => undefined)
}

async function openAgentConversation(conversationId: string) {
  await agent.open(workspaceId.value, siteId.value, conversationId)
}

async function answerAgentQuestion(requestId: string, answers: Record<string, string>) {
  await agent.answer(requestId, answers)
}

async function approveAgentAction(requestId: string, decision: Parameters<typeof agent.approve>[1]) {
  await agent.approve(requestId, decision)
}

async function grantAgentConsent(kind: Parameters<typeof agent.consent>[0], granted: boolean) {
  await agent.consent(kind, granted)
}

async function highlightGeneratedComponent(componentId: string) {
  await nextTick()
  const trigger = Array.from(registryPanel.value?.$el.querySelectorAll<HTMLElement>('[data-component]') || [])
    .find(candidate => candidate.dataset.component === componentId)
  const row = trigger?.closest<HTMLElement>('.component-row')
  if (!row) return
  row.classList.add('component-row--generated')
  row.tabIndex = -1
  row.focus({ preventScroll: true })
  row.scrollIntoView?.({ behavior: 'smooth', block: 'center' })
  if (highlightTimer) clearTimeout(highlightTimer)
  highlightTimer = setTimeout(() => row.classList.remove('component-row--generated'), 4000)
}

async function loadComponents() {
  try {
    registry.value = await api.get<ComponentRegistryResponse>(`${base.value}/components`)
    registryError.value = ''
  } catch (cause) {
    registryError.value = message(cause, 'Could not refresh local content components.')
  }
}

async function run(taskId: string) {
  if (!bootstrap.isLocal.value) return
  busyTask.value = taskId
  try {
    const result = await api.post<TaskRunResult>(`${base.value}/tasks/${encodeURIComponent(taskId)}/run`)
    if (result.job) watchJob(result.job, async (job) => {
      if (!bootstrap.isLocal.value || !shouldRefreshComponents(job, workspaceId.value, siteId.value)) return
      await loadComponents()
      if (job.taskId !== 'install' || closed) return
      try {
        const installed = await api.get<Site>(base.value)
        if (!closed && bootstrap.isLocal.value) site.value = installed
      } catch (cause) {
        error.value = message(cause, 'Reload to check the installation and choose your homepage.')
      }
    })
    if (result.process) watchProcess(result.process)
  } catch (cause) {
    error.value = message(cause, 'Task failed to start.')
  } finally {
    busyTask.value = ''
  }
}

async function homepageConfigured(updated: Site) {
  if (closed || updated.id !== siteId.value) return
  site.value = updated
  error.value = ''
  await nextTick()
  homepageNotice.value?.focus()
}

async function start(taskId: string) {
  if (!bootstrap.isLocal.value) return
  busyTask.value = taskId
  error.value = ''
  try {
    watchProcess(await api.post<ProcessSnapshot>(`${base.value}/processes/${encodeURIComponent(taskId)}/start`))
  } catch (cause) {
    error.value = message(cause, 'Process failed to start.')
  } finally {
    busyTask.value = ''
  }
}

async function rebuildRegistry() {
  if (!bootstrap.isLocal.value) return
  rebuilding.value = true
  registryError.value = ''
  try {
    const job = await api.post<JobSnapshot>(`${base.value}/components/registry/rebuild`)
    watchJob(job, async (snapshot) => {
      rebuilding.value = false
      if (snapshot.status === 'succeeded') await loadComponents()
      else registryError.value = snapshot.error?.message || 'Component registry rebuild did not complete.'
    })
  } catch (cause) {
    rebuilding.value = false
    registryError.value = message(cause, 'Could not start the component registry rebuild.')
  }
}

async function openComponent(componentId: string) {
  if (!bootstrap.isLocal.value) return
  openingId.value = componentId
  registryError.value = ''
  try {
    await api.post(`${base.value}/components/${encodeURIComponent(componentId)}/open`)
  } catch (cause) {
    registryError.value = message(cause, 'Could not open the component source.')
  } finally {
    openingId.value = ''
  }
}

async function startPreviewHost() {
  if (!bootstrap.isLocal.value) return
  previewBusy.value = true
  registryError.value = ''
  try {
    previewHost.value = await api.post<ComponentPreviewHost>(`${base.value}/components/preview-host/start`)
    schedulePreviewPoll()
  } catch (cause) {
    previewHost.value = { status: 'failed', problem: message(cause, 'Could not start the preview host.') }
  } finally {
    previewBusy.value = false
  }
}

async function stopPreviewHost() {
  if (!bootstrap.isLocal.value) return
  previewBusy.value = true
  registryError.value = ''
  if (previewPoll) clearTimeout(previewPoll)
  previewPoll = undefined
  try {
    previewHost.value = await api.post<ComponentPreviewHost>(`${base.value}/components/preview-host/stop`)
  } catch (cause) {
    registryError.value = message(cause, 'Could not stop the preview host.')
  } finally {
    previewBusy.value = false
  }
}

function schedulePreviewPoll() {
  if (previewPoll) clearTimeout(previewPoll)
  previewPoll = undefined
  if (!bootstrap.isLocal.value || (previewHost.value.status !== 'starting' && !previewingComponent.value)) return
  previewPoll = setTimeout(async () => {
    previewPoll = undefined
    try {
      previewHost.value = await api.get<ComponentPreviewHost>(`${base.value}/components/preview-host`)
    } catch (cause) {
      previewHost.value = { status: 'failed', problem: message(cause, 'Could not inspect the preview host.') }
    }
    schedulePreviewPoll()
  }, 500)
}

function previewComponent(componentId: string, trigger: HTMLButtonElement) {
  const component = registry.value.components.find(candidate => candidate.id === componentId)
  if (!component || previewHost.value.status !== 'ready') return
  previewReturnFocus.value = trigger
  previewingComponent.value = component
  schedulePreviewPoll()
}

function closePreview() {
  previewingComponent.value = undefined
  schedulePreviewPoll()
}

function watchJob(job: JobSnapshot, onTerminal?: (job: JobSnapshot) => void | Promise<void>) {
  unsubscribe?.()
  activeJob.value = job
  activity.trackJob(job)
  connected.value = true
  let completed = false
  const finish = (snapshot: JobSnapshot) => {
    if (completed || !terminalJob(snapshot.status)) return
    completed = true
    void onTerminal?.(snapshot)
  }
  finish(job)
  if (completed) return
  unsubscribe = hub.subscribe('job', job.id, async (_event: ActivityEvent) => {
    const snapshot = await api.get<JobSnapshot>(`/jobs/${job.id}`)
    activeJob.value = snapshot
    activity.trackJob(snapshot)
    connected.value = true
    finish(snapshot)
  })
}

function watchProcess(process: ProcessSnapshot, select = true) {
  if (closed || process.workspaceId !== workspaceId.value || process.siteId !== siteId.value) return
  const { taskId } = process
  processSubscriptions.get(taskId)?.()
  processSubscriptions.delete(taskId)
  processes.value[taskId] = process
  if (select) selectedProcess.value = taskId
  activity.trackProcess(process)
  connected.value = true
  if (process.status !== 'running' && process.status !== 'stopping') return
  let latest = 0
  const refresh = async () => {
    const read = ++latest
    const snapshot = await api.get<ProcessSnapshot>(`/processes/${process.id}`)
    const current = processes.value[taskId]
    if (closed || read !== latest || snapshot.id !== current?.id) return
    if (current.status !== 'running' && current.status !== 'stopping') return
    processes.value[taskId] = snapshot
    activity.trackProcess(snapshot)
    connected.value = true
    if (snapshot.status !== 'running' && snapshot.status !== 'stopping') {
      processSubscriptions.get(taskId)?.()
      processSubscriptions.delete(taskId)
    }
  }
  processSubscriptions.set(taskId, hub.subscribe('process', process.id, refresh, refresh))
}

async function processAction(action: 'stop' | 'restart') {
  const current = activeProcess.value
  if (!bootstrap.isLocal.value || !current || busyTask.value) return
  busyTask.value = current.taskId
  error.value = ''
  try {
    const snapshot = await api.post<ProcessSnapshot>(`/processes/${current.id}/${action}`)
    if (processes.value[current.taskId]?.id === current.id) watchProcess(snapshot, selectedProcess.value === current.taskId)
  } catch (cause) {
    error.value = message(cause, `Could not ${action} the process.`)
  } finally {
    busyTask.value = ''
  }
}

function terminalJob(status: JobSnapshot['status']) {
  return status === 'succeeded' || status === 'failed' || status === 'cancelled'
}

function message(cause: unknown, fallback: string) {
  return cause instanceof Error ? cause.message : fallback
}
</script>

<template>
  <section class="page-sheet">
    <p v-if="error" class="notice notice--error">{{ error }}</p>
    <template v-if="site">
      <header class="page-header">
        <div>
          <p class="eyebrow">Site detail</p>
          <h1>{{ site.name }}</h1>
          <code>{{ site.root }}</code>
        </div>
        <span class="status-lozenge">{{ !site.dependenciesInstalled ? 'Install required' : awaitingHomepage ? 'Choose a homepage' : 'Ready' }}</span>
      </header>

      <section v-if="!isManaged && bootstrap.isLocal.value && awaitingHomepage && site.dependenciesInstalled && !installRunning"
        class="panel homepage-step" aria-labelledby="homepage-heading">
        <h2 id="homepage-heading">Choose a homepage</h2>
        <HomepageChooser :key="base" :site-path="base" :choices="site.homepage?.choices ?? []"
          :busy="Boolean(busyTask) || rebuilding" @configured="homepageConfigured" />
      </section>
      <p v-else-if="!isManaged && bootstrap.isLocal.value && site.homepage && !localSiteURL" ref="homepageNotice"
        class="notice" role="status" tabindex="-1">
        <template v-if="awaitingHomepage">Finish installing dependencies to choose an empty site or an editable homepage.</template>
        <template v-else-if="site.homepage.template === 'empty'">Empty site selected. Start the dev server to create your own homepage in Content Builder.</template>
        <template v-else>{{ site.homepage.name }} selected. Start development to create an editable Home page in an unused database. Replace the sample email and remove the prompt guide before launch.</template>
      </p>

      <RunningSite v-if="!isManaged && bootstrap.isLocal.value && localSiteURL" :origin="localSiteURL" :label="preview?.label"
        :builder-url="supportsEditor(site.modules) ? (preview?.builderURL ?? builderURL(activeProcess)) : ''" />

      <div v-if="isManaged" class="site-detail-grid" data-testid="site-managed">
        <aside class="site-detail-rail">
          <DevSessionCard v-if="bootstrap.has('dev-sessions')" :workspace-id="workspaceId" :site-id="siteId" @update="devView = $event">
            <div class="button-row"><NuxtLink class="compact-button" :to="`/workspaces/${workspaceId}/dev/${siteId}`">Open dev page</NuxtLink></div>
            <p v-if="bootstrap.has('component-generate') || bootstrap.has('llm-request')" class="site-managed__meta">LLM · {{ modelLabel(bootstrap.state.value?.agent) }}</p>
          </DevSessionCard>
          <section v-if="devSiteUrl || prodView?.previewUrl || prodView?.publicUrl" class="panel" data-testid="site-links">
            <p class="eyebrow">Open the site</p>
            <ul class="site-managed__links">
              <li v-if="devSiteUrl && devView?.status === 'ready'"><a :href="`${devSiteUrl}/`" target="_blank" rel="noreferrer">Dev site ↗</a><small>nuxt dev, live code</small></li>
              <li v-if="devSiteUrl && devView?.status === 'ready'"><a :href="`${devSiteUrl}/builder/`" target="_blank" rel="noreferrer">Dev builder ↗</a><small>editor on the dev server</small></li>
              <li v-else-if="devSiteUrl"><span>Dev site</span><small>offline while the dev server is stopped</small></li>
              <li v-if="prodView?.previewUrl"><a :href="prodView.previewUrl" target="_blank" rel="noreferrer">Production preview ↗</a><small>live release, tailnet only</small></li>
              <li v-if="prodView?.publicUrl"><a :href="prodView.publicUrl" target="_blank" rel="noreferrer">Public site ↗</a><small>{{ prodView.publicUrl.replace(/^https?:\/\//, '') }}</small></li>
            </ul>
          </section>
          <section class="panel fingerprint-panel">
            <p class="eyebrow">Project fingerprint</p>
            <dl class="review-list">
              <div><dt>Package</dt><dd>{{ site.packageName || '—' }}</dd></div>
              <div><dt>Runtime</dt><dd>{{ siteRuntimeLabel(site) }}</dd></div>
              <div><dt>Lockfiles</dt><dd>{{ site.lockfiles.join(', ') || 'None' }}</dd></div>
              <div><dt>Dependencies</dt><dd>{{ Object.keys(site.dependencies).length + Object.keys(site.devDependencies).length }}</dd></div>
            </dl>
            <div class="chip-row"><span v-for="module in site.modules" :key="module">{{ module }}</span></div>
          </section>
        </aside>
        <div class="site-managed__main">
          <ProductionPanel v-if="bootstrap.has('prod-releases')" :workspace-id="workspaceId" :site-id="siteId" />
          <section class="panel">
            <p class="eyebrow">Content components · {{ registry.status }}</p>
            <h2>{{ registry.components.length }} components</h2>
            <p v-if="registryError" class="notice notice--error">{{ registryError }}</p>
            <p v-else-if="registry.problem" class="notice">{{ registry.problem }}</p>
            <table class="services-table">
              <thead><tr><th>Component</th><th>Source</th><th>Props</th></tr></thead>
              <tbody>
                <tr v-for="component in registry.components" :key="component.id"><td><strong>{{ component.label || component.id }}</strong><br><code>{{ component.id }}</code></td><td><code>{{ component.source }}</code></td><td>{{ component.propCount }}</td></tr>
              </tbody>
            </table>
          </section>
        </div>
      </div>

      <div v-else-if="bootstrap.isLocal.value" class="site-detail-grid">
        <aside class="site-detail-rail">
          <section class="panel task-panel" aria-label="Curated tasks">
            <p class="eyebrow">Curated tasks</p>
            <h2>Operations</h2>
            <p v-for="warning in site.warnings?.filter(item => item.code === 'site.builds_incomplete')" :key="warning.code" class="notice notice--error">{{ warning.message }}</p>
            <TaskList :tasks="tasks" :busy-task="busyTask || pendingTask" :active-process="activeProcess" :split-builds="site.splitBuilds"
              :processes="processes" :awaiting-homepage="awaitingHomepage" @run="run" @start="start" @select="selectedProcess = $event" />
            <SiteEditorSetup v-if="supportsEditor(site.modules)" :site-path="base" :site-name="site.name" />
          </section>
          <section class="panel fingerprint-panel">
            <p class="eyebrow">Project fingerprint</p>
            <dl class="review-list">
              <div><dt>Package</dt><dd>{{ site.packageName || '—' }}</dd></div>
              <div><dt>Runtime</dt><dd>{{ siteRuntimeLabel(site) }}</dd></div>
              <div><dt>Lockfiles</dt><dd>{{ site.lockfiles.join(', ') || 'None' }}</dd></div>
              <div><dt>Dependencies</dt><dd>{{ Object.keys(site.dependencies).length + Object.keys(site.devDependencies).length }}</dd></div>
            </dl>
            <div class="chip-row"><span v-for="module in site.modules" :key="module">{{ module }}</span></div>
          </section>
        </aside>

        <ComponentRegistryPanel
          ref="registryPanel"
          :registry="registry"
          :rebuilding="rebuilding"
          :opening-id="openingId"
          :error="registryError"
          :preview-host="previewHost"
          :preview-busy="previewBusy"
          :awaiting-homepage="awaitingHomepage"
          :previewing-id="previewingComponent?.id || ''"
          @rebuild="rebuildRegistry"
          @open="openComponent"
          @start-preview-host="startPreviewHost"
          @stop-preview-host="stopPreviewHost"
          @preview="previewComponent"
        >
          <template #generator>
            <ComponentGenerator
              :readiness="agentReadiness"
              :conversations="agentConversationsView"
              :conversation="agentConversationView"
              :busy="agentBusy"
              :error="agentError || ''"
              @create="createAgentConversation"
              @connect-database="agent.connectDatabase"
              @open="openAgentConversation"
              @follow-up="followUp"
              @answer="answerAgentQuestion"
              @approve="approveAgentAction"
              @consent="grantAgentConsent"
              @interrupt="agent.interrupt"
            />
            <button
              v-if="agentConversation?.registry.state === 'failed'"
              class="compact-button"
              type="button"
              data-action="retry-agent-registry"
              :disabled="rebuilding"
              @click="rebuildRegistry"
            >Retry rebuild</button>
          </template>
        </ComponentRegistryPanel>
      </div>

      <section v-if="activeJob && (!activeProcess || site.splitBuilds) && bootstrap.isLocal.value" class="panel panel--dark">
        <header class="process-header">
          <div>
            <p class="eyebrow">Latest job</p>
            <h2>{{ activeJob.status }}</h2>
            <code class="activity-kind">{{ activeJob.taskId && site.splitBuilds ? activeJob.taskId : activeJob.type }}</code>
          </div>
        </header>
        <LogViewer :events="activeJob.events || []" :connected="connected" :complete="terminalJob(activeJob.status)" />
      </section>
      <section v-if="activeProcess && bootstrap.isLocal.value" class="panel panel--dark">
        <header class="process-header">
          <div>
            <p class="eyebrow">Current activity</p>
            <h2>{{ activeProcess.status }}</h2>
            <code class="activity-kind">{{ activeProcess.taskId }}</code>
          </div>
          <div class="button-row">
            <button class="compact-button" type="button" :disabled="Boolean(busyTask) || activeProcess.status === 'stopping'" @click="processAction('restart')">Restart</button>
            <button class="compact-button compact-button--danger" type="button" :disabled="Boolean(busyTask) || activeProcess.status !== 'running'" @click="processAction('stop')">Stop</button>
          </div>
        </header>
        <div v-if="activeProcess.status === 'running' && activeProcess.urls.length" class="url-list">
          <a v-for="url in activeProcess.urls" :key="url" :href="url" target="_blank" rel="noreferrer">{{ url }} ↗</a>
        </div>
        <LogViewer :events="activeProcess.events || []" :connected="connected" />
      </section>

      <ComponentPreviewOverlay
        v-if="previewingComponent && bootstrap.isLocal.value"
        :open="true"
        :component="previewingComponent"
        :preview-host="previewHost"
        :return-focus="previewReturnFocus"
        @close="closePreview"
        @restart-host="startPreviewHost"
      />
    </template>
    <p v-else-if="!error" class="empty-state">Inspecting site and task catalog…</p>
  </section>
</template>

<style scoped>
.homepage-step { margin: 0 0 1.5rem; padding: clamp(1rem, 2cqi, 2rem); }
.homepage-step h2 { margin: 0 0 1rem; font: 650 1.45rem/1.2 var(--display); }
.site-managed__main { display: grid; gap: 1rem; min-width: 0; }
.site-managed__meta { margin: .4rem 0; font: .72rem/1.5 var(--mono); color: #4c5651; }
.site-managed__links { display: grid; gap: .55rem; margin: .4rem 0 0; padding: 0; list-style: none; font: .76rem/1.4 var(--mono); }
.site-managed__links a { font-weight: 700; color: var(--ink); }
.site-managed__links small { display: block; color: #4c5651; font-size: .66rem; }
.site-detail-grid {
  display: grid;
  grid-template-columns: minmax(15rem, .62fr) minmax(0, 1.38fr);
  align-items: start;
  gap: 1rem;
  margin-bottom: 1rem;
}

.site-detail-rail {
  display: grid;
  gap: 1rem;
  min-width: 0;
}

.site-detail-rail .panel,
.site-detail-grid :deep(.component-registry) {
  margin-top: 0;
}

.task-panel h2 {
  margin: 0 0 .9rem;
  font: 700 clamp(1.15rem, 1.8vw, 1.45rem)/1 var(--display);
  text-transform: uppercase;
}

.fingerprint-panel .eyebrow {
  margin-bottom: .65rem;
}

.activity-kind {
  display: block;
  margin-top: .45rem;
  color: var(--cyan);
  font: .6rem/1.3 var(--mono);
}

@media (max-width: 880px) {
  .site-detail-grid {
    grid-template-columns: 1fr;
  }

  .site-detail-grid :deep(.component-registry) {
    order: 1;
  }

  .site-detail-rail {
    order: 2;
  }
}
</style>
