<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import AgentHealthCard from '../components/system/AgentHealthCard.vue'
import HealthCard from '../components/system/HealthCard.vue'
import type { JobSnapshot, SystemHealth } from '../types/api'

const api = useApi()
const selection = useWorkspace()
const activity = useActivityStore()
const bootstrap = useBootstrap()
const health = ref<SystemHealth>()
const busy = ref('')
const loading = ref(false)
const error = ref('')

// Managed workspaces expose toolchain health for inspection only.
const canRepair = bootstrap.isLocal
const cards = computed(() => health.value ? [
  { name: 'Git', component: 'git', health: health.value.git, repairable: canRepair.value },
  { name: 'Bun', component: 'bun', health: health.value.bun, repairable: canRepair.value },
  { name: canRepair.value ? 'Node.js with npm' : 'Node.js', component: 'node', health: health.value.node, repairable: canRepair.value },
  { name: 'CouchDB', component: 'couchdb', health: health.value.couchdb, repairable: canRepair.value },
] : [])

const endpoint = computed(() => {
  if (canRepair.value) return '/system/health'
  if (!bootstrap.isManaged.value || !selection.activeWorkspaceId.value) return ''
  return `/workspaces/${encodeURIComponent(selection.activeWorkspaceId.value)}/health`
})
let revision = 0
watch(endpoint, () => { health.value = undefined; void load() }, { immediate: true })
async function load() {
  const request = ++revision
  error.value = ''
  loading.value = true
  try {
    if (!endpoint.value) return
    const result = await api.get<SystemHealth>(endpoint.value)
    if (request === revision) health.value = result
  } catch (cause) {
    if (request !== revision) return
    health.value = undefined
    error.value = cause instanceof Error ? cause.message : 'Health inspection failed.'
  } finally {
    if (request === revision) loading.value = false
  }
}

async function repair(component: string) {
  if (!canRepair.value || busy.value || loading.value) return
  busy.value = component
  try {
    const job = await api.post<JobSnapshot>(`/system/dependencies/${encodeURIComponent(component)}/install`)
    activity.trackJob(job)
    await navigateTo('/activity')
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : 'Could not start the repair.'
  } finally {
    busy.value = ''
  }
}
</script>

<template>
  <section class="page-sheet">
    <header class="page-header">
      <div>
        <p class="eyebrow">Dependencies</p>
        <h1>System</h1>
        <p v-if="canRepair">Each site needs either Bun or Node.js with npm. You can leave the other runtime uninstalled. Repairs always require confirmation.</p>
        <p v-else>Independent checks for the tools CouchFusion uses.</p>
      </div>
      <button class="compact-button" type="button" :disabled="!endpoint || loading || Boolean(busy)" @click="load">{{ loading ? 'Checking…' : 'Run checks' }}</button>
    </header>
    <p v-if="error" class="notice notice--error" role="alert">{{ error }}</p>
    <div v-if="cards.length" class="health-grid">
      <HealthCard v-for="card in cards" :key="card.component" v-bind="card" :busy="Boolean(busy) || loading" @repair="repair" />
      <AgentHealthCard v-if="bootstrap.isLocal.value && health?.agent" :readiness="health.agent" />
    </div>
    <div v-else-if="!error" class="empty-state" role="status">
      <p v-if="loading">Checking dependencies…</p>
      <p v-else-if="bootstrap.isManaged.value">Select a workspace to inspect its dependencies.</p>
      <p v-else>Waiting for a verified connection.</p>
    </div>
  </section>
</template>
