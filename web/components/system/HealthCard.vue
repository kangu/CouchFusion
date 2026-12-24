<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import type { DependencyHealth } from '../../types/api'

const props = defineProps<{ name: string; component: string; health: DependencyHealth; repairable?: boolean; busy?: boolean; installState?: string }>()
const emit = defineEmits<{ repair: [component: string] }>()
const confirming = ref(false)
const opener = ref<HTMLButtonElement>()
const back = ref<HTMLButtonElement>()
const method = computed(() => {
  const { component, health } = props
  if (health.available || !props.repairable) return ''
  if (component === 'bun' && health.installMethod === 'bun') return 'the Bun installer'
  if (!['git', 'node', 'couchdb'].includes(component)) return ''
  if (health.installMethod === 'homebrew') return 'Homebrew'
  return health.installMethod === 'apt' ? 'apt' : ''
})

watch(() => props.health, () => { confirming.value = false })
async function review(open: boolean) {
  confirming.value = open
  await nextTick()
  if (open) back.value?.focus()
  else opener.value?.focus()
}
function submit() {
  if (!confirming.value || !method.value || props.busy) return
  confirming.value = false
  emit('repair', props.component)
}
</script>

<template>
  <article class="health-card" :class="{ 'health-card--down': !installState && !health.available }">
    <header>
      <span class="signal" :class="{ 'signal--waiting': installState, 'signal--danger': !installState && !health.available }" />
      <h2>{{ name }}</h2>
    </header>
    <p v-if="installState" class="health-card__state" role="status">{{ installState }}</p>
    <p v-else-if="health.available" class="health-card__state">
      Available <code v-if="health.version">{{ health.version }}</code>
    </p>
    <p v-else class="health-card__state">{{ health.problem || (method ? 'Missing' : 'Unavailable') }}</p>
    <small v-if="health.available && health.problem">{{ health.problem }}</small>
    <small v-if="health.path">{{ health.path }}</small>
    <template v-if="method && !installState">
      <button v-if="!confirming" ref="opener" type="button" class="compact-button" :disabled="busy" @click="review(true)">Set up {{ name }}</button>
      <div v-else class="repair-confirm" @keydown.esc.prevent="review(false)">
        <p>Install {{ name }} on this computer using {{ method }}?</p>
        <p v-if="component === 'couchdb'">This starts a database on 127.0.0.1:5984 and saves its admin login locally. You can view the password once.</p>
        <p v-if="component === 'bun'">This downloads Bun from bun.com and updates your shell profile.</p>
        <p v-if="component === 'node'">This installs Node.js and npm for local site tasks. Existing sites keep their runtime.</p>
        <p v-if="method === 'apt'">This uses existing sudo access. CouchFusion won’t ask for a password.</p>
        <div class="button-row">
          <button ref="back" type="button" class="compact-button" @click="review(false)">Back</button>
          <button type="button" class="compact-button compact-button--primary" :disabled="busy" @click="submit">Install {{ name }}</button>
        </div>
      </div>
    </template>
    <div v-else-if="repairable && !health.available && !installState" class="manual-repair">
      <p v-if="component === 'node'">Install Node.js LTS with npm from nodejs.org. Check <code>node --version</code> and <code>npm --version</code>.</p>
      <p v-else-if="component === 'git'">Use your system’s package manager and verify with <code>git --version</code>.</p>
      <p v-else-if="component === 'bun'">Follow the setup at bun.com and verify with <code>bun --version</code>.</p>
      <p v-else>Follow the single-node setup at docs.couchdb.org and check the service on 127.0.0.1:5984.</p>
    </div>
  </article>
</template>

<style scoped>
.health-card { min-width: 0; overflow-wrap: anywhere; }
.health-card header h2 { margin: 0; font-size: 1.15rem; text-transform: none; }
.health-card .health-card__state { min-height: 0; margin: .65rem 0; }
.health-card small, .health-card__state { overflow-wrap: anywhere; }
.health-card__state code { display: block; margin-top: .2rem; }
.runway-section .health-card { display: flex; flex-wrap: wrap; align-items: center; justify-content: space-between; gap: .55rem; padding: .85rem 0; border: 0; border-bottom: 1px solid var(--line-paper); background: transparent; }
.runway-section .health-card .health-card__state { margin: 0; font-size: .9rem; }
.runway-section .health-card .health-card__state code { display: inline; padding-left: .4rem; }
.runway-section .health-card small { flex-basis: 100%; margin: 0; font-size: .73rem; }
.runway-section .health-card .repair-confirm { flex-basis: 100%; margin: 0; border-top: 0; padding: 0; }
.runway-section .health-card .repair-confirm p { margin: .15rem 0 .7rem; }
.repair-confirm, .manual-repair { font-size: .93rem; line-height: 1.5; }
.repair-confirm { padding-top: .25rem; }
.repair-confirm .button-row { flex-wrap: wrap; }
</style>
