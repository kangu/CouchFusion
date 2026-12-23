<script setup lang="ts">
import { computed, nextTick, ref } from 'vue'
import type { NavigationItem, SiteLink } from '../../types/navigation'
import SiteMark from './SiteMark.vue'
import StudioIcon from './StudioIcon.vue'

const props = defineProps<{ pages: NavigationItem[]; sites: SiteLink[] }>()
const emit = defineEmits<{ close: []; follow: [to: string] }>()
const { workspaces, activeWorkspaceId, validate } = useWorkspace()
const dialog = ref<HTMLDialogElement>()
const input = ref<HTMLInputElement>()
const mode = ref<'switch' | 'search'>('search')
const query = ref('')
const error = ref(false)
const matches = computed(() => {
  const keyword = query.value.trim().toLowerCase()
  return [...props.sites, ...props.pages].filter(item => {
    const details = 'mark' in item ? `${item.status} ${item.port ? 'localhost:' + item.port : ''}` : ''
    return `${item.label} ${details}`.toLowerCase().includes(keyword)
  })
})

async function open(type: 'switch' | 'search') {
  mode.value = type
  query.value = ''
  error.value = false
  await nextTick()
  dialog.value?.showModal()
  if (type === 'search') {
    input.value?.focus()
  } else {
    dialog.value?.querySelector<HTMLAnchorElement>('.nav-choice')?.focus()
    try { await validate() } catch { error.value = true }
  }
}

function close() { dialog.value?.close() }

function move(event: KeyboardEvent) {
  const items = [...(dialog.value?.querySelectorAll<HTMLAnchorElement>('a.nav-choice') ?? [])]
  if (!items.length) return
  const i = items.findIndex(item => item === document.activeElement)
  if (event.key === 'ArrowUp') {
    if (i === 0 && input.value) input.value.focus()
    else items[i <= 0 ? items.length - 1 : i - 1]?.focus()
  } else items[(i + 1) % items.length]?.focus()
}

function follow(to: string) {
  close()
  emit('follow', to)
}

function enter() {
  const first = matches.value[0]
  if (first) follow(first.to)
}

defineExpose({ open, close })
</script>

<template>
  <dialog ref="dialog" class="studio-pop studio-surface" aria-labelledby="nav-dialog-title" @close="$emit('close')"
    @click.self="close" @keydown.esc.stop.prevent="close"
    @keydown.down.prevent="move" @keydown.up.prevent="move">
    <div class="studio-pop__body">
      <header>
        <h2 id="nav-dialog-title">{{ mode === 'switch' ? 'Switch workspace' : 'Jump to' }}</h2>
        <button type="button" class="nav-tool" aria-label="Close dialog" @click="close"><StudioIcon name="close" /></button>
      </header>
      <template v-if="mode === 'switch'">
        <p v-if="error" class="nav-empty">Could not refresh workspaces.</p>
        <div class="nav-choices">
          <template v-for="ws in workspaces" :key="ws.id">
            <a v-if="ws.available !== false" class="nav-choice" :title="ws.root"
              :href="`/workspaces/${encodeURIComponent(ws.id)}/sites`" @click.prevent="follow(`/workspaces/${encodeURIComponent(ws.id)}/sites`)">
              <StudioIcon name="folder" /><span>{{ ws.name || ws.id }}</span>
              <template v-if="ws.id === activeWorkspaceId"><span class="sr-only">Current workspace</span><StudioIcon name="select" /></template>
            </a>
            <span v-else class="nav-choice" aria-disabled="true" :title="ws.problem">
              <StudioIcon name="folder" /><span>{{ ws.name || ws.id }}</span><small>Unavailable</small>
            </span>
          </template>
        </div>
        <a class="nav-choice nav-choice--all" href="/" @click.prevent="follow('/')">
          <StudioIcon name="workspaces" /> All workspaces
        </a>
      </template>
      <template v-else>
        <label class="studio-query">
          <StudioIcon name="search" />
          <input ref="input" v-model="query" type="search" aria-label="Find a site or page"
            placeholder="Find a site or page" autocomplete="off" @keydown.enter.prevent="enter">
        </label>
        <div class="nav-choices" role="group" aria-label="Search results">
          <a v-for="item in matches" :key="item.to" class="nav-choice" :href="item.to" @click.prevent="follow(item.to)">
            <SiteMark v-if="'mark' in item" :index="item.mark" />
            <StudioIcon v-else :name="item.icon" />
            <span>{{ item.label }}</span>
            <small v-if="'mark' in item && item.port">:{{ item.port }}</small>
          </a>
          <p v-if="!matches.length" class="nav-empty" role="status">No matching sites or pages</p>
        </div>
      </template>
    </div>
  </dialog>
</template>
