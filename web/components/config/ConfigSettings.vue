<script setup lang="ts">
import { ApiClientError, LOCAL_SIGN_IN_HINT } from '../../composables/useApi'
import { describeLocalError, useConfigResource } from '../../composables/useConfigResource'
import type { AgentReadiness, CodingProvider, EffectiveConfig, WorkspaceConfigEdit, WorkspaceSummary } from '../../types/api'
import ConfigEditor from './ConfigEditor.vue'
import '../../assets/css/settings.css'

const props = defineProps<{ workspaceId?: string; setupMode?: boolean; busy?: boolean }>()
const emit = defineEmits<{ continue: [effective: EffectiveConfig]; pause: [] }>()
const api = useApi()
const selection = useWorkspace()
const { effective, loading, path, load, error, bootstrap } = useConfigResource(() => props.workspaceId ?? '')
const workspace = computed(() => selection.workspaces.value.find(item => item.id === props.workspaceId))
const name = computed(() => workspace.value?.name || 'This workspace')
const title = computed(() => props.setupMode ? 'Set up CouchFusion' : props.workspaceId ? 'Workspace settings' : 'Global settings')
const saving = ref(false)
const stale = ref(false)
const dirty = ref(false)
const draftKey = ref(0)
const saved = ref('')
const notice = ref<HTMLElement>()
const renameDialog = ref<HTMLDialogElement>()
const newName = ref('')
const renameError = ref('')
const renaming = ref(false)

useHead({
  title: () => `${title.value} · CouchFusion`,
  link: [{ rel: 'stylesheet', href: '/fonts/figtree/font.css' }],
})

function beforeUnload(event: BeforeUnloadEvent) {
  if (!dirty.value && !saving.value && !renaming.value) return
  event.preventDefault()
  event.returnValue = true
}
onMounted(() => window.addEventListener('beforeunload', beforeUnload))
onBeforeUnmount(() => window.removeEventListener('beforeunload', beforeUnload))
function canLeave() {
  if (saving.value || renaming.value) return false
  return !dirty.value || window.confirm('Leave settings and discard unsaved changes?')
}
onBeforeRouteLeave(canLeave)
onBeforeRouteUpdate((to, from) => to.path === from.path || canLeave())

function pause() {
  if (props.busy || !canLeave()) return
  if (dirty.value) {
    dirty.value = false
    draftKey.value++
  }
  emit('pause')
}

function markDirty(value: boolean) {
  dirty.value = value
  if (value) saved.value = ''
}

async function reload() {
  if (loading.value || saving.value) return
  saved.value = ''
  if (await load()) {
    stale.value = false
    dirty.value = false
  }
}

function check(provider: CodingProvider) {
  return api.post<AgentReadiness>('/config/agent/check', { provider })
}

async function save(edit: WorkspaceConfigEdit) {
  if (saving.value || loading.value || stale.value || !path.value) return
  saving.value = true
  saved.value = ''
  error.value = ''
  try {
    effective.value = await api.put<EffectiveConfig>(path.value, edit)
    dirty.value = false
    saved.value = props.workspaceId ? 'Workspace configuration saved.' : 'Global settings saved.'
    if (props.setupMode) emit('continue', effective.value)
  } catch (cause) {
    stale.value = cause instanceof ApiClientError && cause.code === 'conflict'
    error.value = describeLocalError(cause)
  } finally {
    saving.value = false
    await nextTick()
    notice.value?.focus()
  }
}

function openRename() {
  newName.value = name.value
  renameError.value = ''
  renameDialog.value?.showModal()
}

async function rename() {
  if (!props.workspaceId || !workspace.value || !bootstrap.isLocal.value || renaming.value || !newName.value.trim()) return
  renaming.value = true
  renameError.value = ''
  try {
    const result = await api.patch<WorkspaceSummary>(`/workspaces/${encodeURIComponent(props.workspaceId)}`, { name: newName.value.trim() })
    workspace.value.name = result.name
    renameDialog.value?.close()
    saved.value = 'Workspace name saved.'
  } catch (cause) {
    renameError.value = describeLocalError(cause)
  } finally {
    renaming.value = false
  }
}
</script>

<template>
  <section class="settings-sheet">
    <header class="settings-header">
      <div>
        <h1 class="ts-title">{{ title }}</h1>
        <p v-if="workspaceId && bootstrap.isLocal.value">
          <strong>{{ name }}</strong>
          <button v-if="workspace" class="settings-link" type="button" @click="openRename">Rename</button>
        </p>
        <p v-else-if="setupMode">Choose project defaults and an optional coding tool. Next, check local tools and connect a workspace.</p>
        <p v-else-if="bootstrap.isLocal.value">Defaults for new projects and any workspace that inherits them.</p>
      </div>
      <button v-if="setupMode && bootstrap.isLocal.value" type="button" class="settings-link" :disabled="saving || busy" @click="pause">Pause setup</button>
      <NuxtLink v-else-if="workspaceId && bootstrap.isLocal.value" class="settings-link" to="/settings">Global settings</NuxtLink>
      <NuxtLink v-else-if="!setupMode && bootstrap.isLocal.value && selection.activeWorkspaceId.value" class="settings-link"
        :to="`/workspaces/${selection.activeWorkspaceId.value}/config`">Workspace settings</NuxtLink>
    </header>
    <template v-if="!bootstrap.isLocal.value && !effective">
      <div v-if="bootstrap.error.value || bootstrap.localSessionLost.value" role="alert" class="settings-error">
        <p>{{ bootstrap.localSessionLost.value ? LOCAL_SIGN_IN_HINT : 'Could not verify access to local settings. Check the server connection or open a fresh launch link.' }}</p>
        <button type="button" class="settings-link" @click="bootstrap.load(true)">Retry connection</button>
      </div>
      <p v-else-if="bootstrap.state.value">Configuration is available in the local CouchFusion workbench.</p>
      <p v-else role="status">Checking the server…</p>
    </template>
    <template v-else>
      <p v-if="saved" ref="notice" class="settings-notice" tabindex="-1" role="status">{{ saved }}</p>
      <div v-if="error || bootstrap.localSessionLost.value" ref="notice" class="settings-notice settings-error" tabindex="-1" role="alert">
        <p>{{ bootstrap.localSessionLost.value ? LOCAL_SIGN_IN_HINT : error }}</p>
        <p v-if="stale">Your draft is still shown below. Reloading discards it and loads the latest settings for a new review.</p>
        <button v-if="stale || !effective" type="button" class="settings-link" :disabled="loading" @click="reload">Reload configuration</button>
      </div>
      <p v-if="loading" role="status">Loading settings…</p>
      <ConfigEditor v-if="effective" :key="draftKey" :effective="effective" :saving="saving || loading || Boolean(busy)" :stale="stale || !bootstrap.isLocal.value"
        :setup-mode="Boolean(setupMode)" :check="check" @save="save" @dirty="markDirty" @continue="emit('continue', effective)" />
      <dialog v-if="workspaceId" ref="renameDialog" class="settings-rename" aria-labelledby="rename-title" @cancel="renaming && $event.preventDefault()">
        <form @submit.prevent="rename">
          <h2 id="rename-title">Rename workspace</h2>
          <p>Only the name in your local registry changes. The folder and settings file stay in place.</p>
          <label for="workspace-name" class="setting__label">Display name</label>
          <input id="workspace-name" v-model="newName" required autofocus :disabled="renaming">
          <p v-if="renameError" role="alert" class="settings-error">{{ renameError }}</p>
          <div class="actions">
            <button type="button" class="settings-link" :disabled="renaming" @click="renameDialog?.close()">Cancel</button>
            <button type="submit" class="ts-button" :disabled="!bootstrap.isLocal.value || renaming || !newName.trim() || newName.trim() === name">Save name</button>
          </div>
        </form>
      </dialog>
    </template>
  </section>
</template>
