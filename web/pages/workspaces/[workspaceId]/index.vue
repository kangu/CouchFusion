<script setup lang="ts">
import type { WorkspaceDetail } from '../../../types/api'
definePageMeta({ middleware: 'workspace', key: route => route.path })
const route = useRoute()
const inspect = useWorkspaceReader()
const workspace = ref<WorkspaceDetail>()
const error = ref('')
const bootstrap = useBootstrap()
onMounted(async () => {
  try {
    workspace.value = await inspect(String(route.params.workspaceId))
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : 'Workspace unavailable.'
  }
})
</script>
<template><section class="page-sheet"><p v-if="error" class="notice notice--error">{{ error }}</p><template v-else-if="workspace"><header class="page-header"><div><p class="eyebrow">Workspace overview</p><h1>{{ workspace.name }}</h1><code>{{ workspace.root }}</code></div><span class="status-lozenge">{{ workspace.available ? 'Operational' : 'Unavailable' }}</span></header><p v-if="workspace.problem" class="notice notice--error">{{ workspace.problem }}</p><div class="metric-grid"><NuxtLink :to="`/workspaces/${workspace.id}/sites`"><strong>{{ workspace.sites.length }}</strong><span>Sites</span></NuxtLink><NuxtLink :to="`/workspaces/${workspace.id}/layers`"><strong>{{ workspace.layers.length }}</strong><span>Layers</span></NuxtLink><NuxtLink v-if="bootstrap.isLocal.value" :to="`/workspaces/${workspace.id}/config`"><strong>{{ workspace.warnings.length }}</strong><span>Warnings</span></NuxtLink></div><section v-if="bootstrap.has('dev-sessions') && workspace.sites.length" class="panel" data-testid="dev-sessions"><p class="eyebrow">Dev sessions</p><ul><li v-for="site in workspace.sites" :key="site.id"><NuxtLink :to="`/workspaces/${workspace.id}/dev/${site.id}`">Open {{ site.name }} full screen</NuxtLink></li></ul></section><section v-if="workspace.warnings.length" class="panel"><p class="eyebrow">Inspection notes</p><ul><li v-for="warning in workspace.warnings" :key="warning.code"><strong>{{ warning.code }}</strong> — {{ warning.message }}</li></ul></section></template><p v-else class="empty-state">Inspecting workspace…</p></section></template>
