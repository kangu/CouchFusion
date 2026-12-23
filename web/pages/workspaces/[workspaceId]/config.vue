<script setup lang="ts">
import { ApiClientError } from '../../../composables/useApi'
import type { EffectiveConfig, WorkspaceConfigEdit } from '../../../types/api'

definePageMeta({ middleware: 'workspace', key: route => route.path })

const route = useRoute()
const api = useApi()
const path = `/workspaces/${encodeURIComponent(String(route.params.workspaceId))}/config`
const effective = ref<EffectiveConfig>()
const loading = ref(false)
const saving = ref(false)
const stale = ref(false)
const error = ref('')
const saved = ref(false)

onMounted(load)

async function load() {
  if (loading.value || saving.value) return
  loading.value = true
  saved.value = false
  error.value = ''
  try {
    effective.value = await api.get<EffectiveConfig>(path)
    stale.value = false
  } catch (cause) {
    error.value = cause instanceof ApiClientError ? cause.message : 'Could not load workspace configuration.'
  } finally {
    loading.value = false
  }
}

async function save(edit: WorkspaceConfigEdit) {
  if (saving.value || loading.value || stale.value) return
  saving.value = true
  saved.value = false
  error.value = ''
  try {
    effective.value = await api.put<EffectiveConfig>(path, edit)
    saved.value = true
  } catch (cause) {
    stale.value = cause instanceof ApiClientError && cause.code === 'conflict'
    error.value = cause instanceof ApiClientError ? cause.message : 'Could not save workspace configuration.'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <section class="page-sheet">
    <header class="page-header">
      <div>
        <p class="eyebrow">Layered configuration</p>
        <h1>Configuration</h1>
        <p>Changes apply only to this workspace. Other settings keep their current source.</p>
      </div>
    </header>
    <p v-if="saved" class="notice notice--success" role="status">Workspace configuration saved.</p>
    <div v-if="error" class="notice notice--error" role="alert">
      <p>{{ error }}</p>
      <p v-if="stale">Reloading discards the unsaved edit shown below.</p>
      <button v-if="stale || !effective" type="button" class="action-button" @click="load">Reload configuration</button>
    </div>
    <p v-if="loading" class="empty-state">Resolving configuration layers…</p>
    <ConfigEditor v-if="effective" :effective="effective" :saving="saving || loading" :stale="stale" @save="save" />
  </section>
</template>
