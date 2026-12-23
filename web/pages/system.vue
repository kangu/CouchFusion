<script setup lang="ts">
import { computed, onMounted, ref } from 'vue'
import AgentHealthCard from '../components/system/AgentHealthCard.vue'
import HealthCard from '../components/system/HealthCard.vue'
import type { JobSnapshot, SystemHealth } from '../types/api'

const api = useApi()
const selection = useWorkspace()
const activity = useActivityStore()
const bootstrap = useBootstrap()
const health = ref<SystemHealth>()
const busy = ref('')
const error = ref('')

// Managed workspaces expose toolchain health for inspection only.
const canRepair = bootstrap.isLocal
const cards = computed(() => health.value ? [
  { name: 'Git', component: 'git', health: health.value.git, repairable: false },
  { name: 'Bun', component: 'bun', health: health.value.bun, repairable: canRepair.value },
  { name: 'Node.js', component: 'node', health: health.value.node, repairable: false },
  { name: 'CouchDB', component: 'couchdb', health: health.value.couchdb, repairable: canRepair.value },
] : [])

onMounted(load)
async function load() {
  error.value = ''
  try {
    if (!selection.ready.value) await selection.validate()
    if (!selection.activeWorkspaceId.value) return
    health.value = await api.get(`/workspaces/${encodeURIComponent(selection.activeWorkspaceId.value)}/health`)
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : 'Health inspection failed.'
  }
}

async function repair(component: string) {
  if (!canRepair.value || busy.value) return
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
        <p>Independent checks for the tools CouchFusion uses.<template v-if="canRepair"> Repairs always require confirmation.</template></p>
      </div>
      <button class="compact-button" type="button" :disabled="!selection.activeWorkspaceId.value" @click="load">Run checks</button>
    </header>
    <p v-if="error" class="notice notice--error" role="alert">{{ error }}</p>
    <div v-if="cards.length" class="health-grid">
      <HealthCard v-for="card in cards" :key="card.component" v-bind="card" :busy="busy === card.component" @repair="repair" />
      <AgentHealthCard v-if="bootstrap.isLocal.value && health?.agent" :readiness="health.agent" />
    </div>
    <div v-else-if="!error" class="empty-state">
      <h2>{{ selection.activeWorkspaceId.value ? 'Run a system check.' : 'Select a workspace first.' }}</h2>
      <p>Dependency health is evaluated in the active workspace context.</p>
    </div>
  </section>
</template>
