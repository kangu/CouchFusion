<script setup lang="ts">
import { computed, onBeforeUnmount, reactive, ref, watch } from 'vue'
import { ApiClientError } from '../composables/useApi'
import type { ActivityKind } from '../composables/useActivity'
import type { JobSnapshot, ProcessSnapshot } from '../types/api'
import { runningJob } from '../utils/job'

const api = useApi()
const bootstrap = useBootstrap()
const selection = useWorkspace()
const hub = useActivity()
const store = useActivityStore()
const loading = ref(true)
const error = ref('')
const disconnected = reactive(new Set<string>())
const cancelling = reactive(new Set<string>())
const subscriptions = new Map<string, () => void>()
const hasEntries = computed(() => store.jobs.value.length || store.processes.value.length)
let retry: ReturnType<typeof setTimeout> | undefined
let generation = 0

function workspaceName(id?: string) {
  return selection.workspaces.value.find(entry => entry.id === id)?.name
}

function stop(id: string) {
  subscriptions.get(id)?.()
  subscriptions.delete(id)
  disconnected.delete(id)
  cancelling.delete(id)
}

function monitor(kind: ActivityKind, id: string) {
  if (subscriptions.has(id)) return
  const revision = generation
  let reading = false
  let pending = false
  let readRetry: ReturnType<typeof setTimeout> | undefined
  async function refresh() {
    if (revision !== generation || !subscriptions.has(id)) return
    if (readRetry) clearTimeout(readRetry)
    // A replay can deliver hundreds of events together. Read once more if an
    // event arrived during a request, so a final snapshot cannot be missed.
    if (reading) { pending = true; return }
    reading = true
    try {
      do {
        pending = false
        const base = kind === 'job' ? 'jobs' : 'processes'
        const item = await api.get<JobSnapshot | ProcessSnapshot>(`/${base}/${encodeURIComponent(id)}`)
        if (revision !== generation || !subscriptions.has(id)) return
        disconnected.delete(id)
        if ('type' in item) {
          store.trackJob(item)
          if (!runningJob(item)) { stop(id); return }
        } else {
          store.trackProcess(item)
          if (!['running', 'stopping'].includes(item.status)) { stop(id); return }
        }
      } while (pending)
    } catch (cause) {
      if (revision !== generation || !subscriptions.has(id)) return
      if (cause instanceof ApiClientError && ['not_found', 'unauthorized', 'forbidden'].includes(cause.code)) {
        stop(id)
        error.value = 'This entry is no longer available. Check the workspace before trying again.'
      } else {
        disconnected.add(id)
        // A failed snapshot does not necessarily close the event stream.
        // A quiet stream may have no further events to trigger a refresh.
        readRetry = setTimeout(refresh, 1800)
      }
    } finally {
      reading = false
    }
  }
  const unsubscribe = hub.subscribe(kind, id, refresh, refresh)
  subscriptions.set(id, () => {
    if (readRetry) clearTimeout(readRetry)
    unsubscribe()
  })
}

async function restore(revision: number) {
  try {
    const jobs = await api.get<JobSnapshot[]>('/jobs')
    if (revision !== generation) return
    store.jobs.value = jobs
  } catch (cause) {
    if (revision !== generation) return
    // Older launchers can still display work tracked since the last reload.
    if (!(cause instanceof ApiClientError && cause.code === 'not_found')) {
      disconnected.add('history')
      retry = setTimeout(() => restore(revision), 1800)
      return
    }
  }
  disconnected.delete('history')
  loading.value = false
  for (const job of store.jobs.value) if (runningJob(job)) monitor('job', job.id)
  for (const process of store.processes.value) {
    if (['running', 'stopping'].includes(process.status)) monitor('process', process.id)
  }
}

function reset() {
  generation++
  if (retry) clearTimeout(retry)
  for (const id of subscriptions.keys()) stop(id)
  disconnected.clear()
  cancelling.clear()
}

watch([bootstrap.isLocal, bootstrap.isManaged], ([local]) => {
  reset()
  loading.value = local
  if (local) void restore(generation)
}, { immediate: true })
onBeforeUnmount(reset)

async function cancel(id: string) {
  if (!bootstrap.isLocal.value || loading.value || cancelling.has(id) || disconnected.has(id)) return
  cancelling.add(id)
  error.value = ''
  try {
    const job = await api.post<JobSnapshot>(`/jobs/${encodeURIComponent(id)}/cancel`)
    store.trackJob(job)
    if (!runningJob(job)) stop(id)
  } catch {
    cancelling.delete(id)
    error.value = 'Cancellation could not be confirmed. Check the current status before trying again.'
  }
}
</script>

<template>
  <section class="page-sheet">
    <header class="page-header">
      <div>
        <h1>Activity</h1>
        <p>Jobs and site processes from this workbench session.</p>
      </div>
      <span v-if="disconnected.size" role="status" class="status-lozenge">Reconnecting</span>
    </header>
    <p v-if="error" class="notice notice--error" role="alert">{{ error }}</p>
    <p v-if="loading && !hasEntries" role="status">Checking recent jobs…</p>
    <div v-else-if="hasEntries" class="activity-stack">
      <section v-if="store.jobs.value.length" aria-label="Recent jobs">
        <div v-for="job in store.jobs.value" :key="job.id" class="activity-detail">
          <JobStatus :job="job" :workspace-name="workspaceName(job.workspaceId)" :show-details="bootstrap.isLocal.value"
            :local-actions="bootstrap.isLocal.value && !loading" :reconnecting="disconnected.has(job.id)"
            :cancelling="cancelling.has(job.id)" @cancel="cancel" />
          <LogViewer :events="job.events" :connected="!disconnected.has(job.id)" :complete="!runningJob(job)" />
        </div>
      </section>
      <section v-if="store.processes.value.length" aria-label="Managed processes">
        <article v-for="process in store.processes.value" :key="process.id" class="activity-detail">
          <header>
            <div><h2>{{ process.siteId }} · {{ process.taskId }}</h2><code>{{ process.id }}</code></div>
            <span class="status-lozenge">{{ process.status }}</span>
          </header>
          <div class="url-list">
            <a v-for="url in process.urls" :key="url" :href="url" target="_blank" rel="noreferrer">{{ url }} ↗</a>
          </div>
          <LogViewer :events="process.events" :connected="!disconnected.has(process.id)" :complete="!['running', 'stopping'].includes(process.status)" />
        </article>
      </section>
    </div>
    <div v-else class="empty-state">
      <h2>No activity in this session.</h2>
      <p>Start a task in your workspace to see its progress here.</p>
    </div>
  </section>
</template>

<style scoped>
.activity-stack, .activity-stack > section { grid-template-columns: minmax(0, 1fr); }
.activity-detail { min-width: 0; overflow-wrap: anywhere; }
</style>
