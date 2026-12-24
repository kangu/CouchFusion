<script setup lang="ts">
import { nextTick, onBeforeUnmount, onMounted, ref } from 'vue'

const props = defineProps<{ jobId: string }>()
const api = useApi()
const state = ref<'ready' | 'loading' | 'shown' | 'dismissed' | 'unavailable'>('ready')
const password = ref('')
const dismiss = ref<HTMLButtonElement>()
const message = ref<HTMLElement>()

async function reveal() {
  if (state.value !== 'ready') return
  state.value = 'loading'
  try {
    const response = await api.post<{ secret: string }>(`/jobs/${encodeURIComponent(props.jobId)}/secret/consume`)
    if (state.value !== 'loading') return
    if (!response.secret) throw new Error()
    password.value = response.secret
    state.value = 'shown'
    await nextTick()
    dismiss.value?.focus()
  } catch {
    // The response may already have been consumed. Never resubmit the install.
    if (state.value !== 'loading') return
    state.value = 'unavailable'
    await nextTick()
    message.value?.focus()
  }
}

function clear() {
  password.value = ''
  if (state.value === 'shown' || state.value === 'loading') state.value = 'dismissed'
}

async function close() {
  clear()
  await nextTick()
  message.value?.focus()
}

onMounted(() => window.addEventListener('pagehide', clear))
onBeforeUnmount(() => {
  window.removeEventListener('pagehide', clear)
  clear()
})
</script>

<template>
  <section class="password-handoff" aria-label="CouchDB admin login">
    <template v-if="state === 'ready' || state === 'loading'">
      <p>CouchFusion saved the local CouchDB admin login. You can view the password once in this session.</p>
      <button type="button" class="compact-button" :disabled="state === 'loading'" @click="reveal">
        {{ state === 'loading' ? 'Retrieving…' : 'Show password once' }}
      </button>
    </template>
    <template v-else-if="state === 'shown'">
      <p>Save the password for <strong>admin</strong> before dismissing it.</p>
      <code translate="no">{{ password }}</code>
      <button ref="dismiss" type="button" class="compact-button" @click="close" @keydown.esc.prevent="close">Dismiss password</button>
    </template>
    <p v-else ref="message" tabindex="-1" role="status">
      {{ state === 'dismissed' ? 'Password hidden.' : 'The one-time password is unavailable in this session.' }}
      Use the saved local login or reset the admin password through CouchDB. You can keep this installation.
    </p>
  </section>
</template>

<style scoped>
.password-handoff { display: grid; justify-items: start; gap: .75rem; min-width: 0; padding: 1rem; margin-block: 1rem; border-left: 3px solid var(--cyan-deep); background: rgba(23,126,122,.07); }
.password-handoff p { margin: 0; line-height: 1.5; }
.password-handoff code { max-width: 100%; padding: .6rem; font: .9rem/1.5 var(--mono); overflow-wrap: anywhere; user-select: all; color: var(--ink); background: var(--paper-bright); }
</style>
