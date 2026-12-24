<script setup lang="ts">
import { computed, nextTick, onMounted, ref, watch } from 'vue'
import type { ActivityEvent } from '../../types/api'
const props = withDefaults(defineProps<{ events: ActivityEvent[]; connected?: boolean; complete?: boolean; limit?: number }>(), { connected: true, limit: 500 })
const visibleEvents = computed(() => props.events.slice(-props.limit))
const output = ref<HTMLPreElement>()
function followOutput() {
  if (output.value) output.value.scrollTop = output.value.scrollHeight
}
onMounted(() => { if (!props.complete) followOutput() })
watch(() => visibleEvents.value.at(-1)?.id, () => {
  // Check before Vue appends the next line. Leave scrollback alone while reading.
  const el = output.value
  if (el && el.scrollHeight - el.clientHeight - el.scrollTop <= 24) void nextTick(followOutput)
})
</script>

<template>
  <section class="log-viewer" aria-label="Activity log">
    <header><span v-if="!complete" class="signal" :class="{ 'signal--waiting': !connected }" /><strong>{{ complete ? 'Final output' : connected ? 'Live output' : 'Reconnecting' }}</strong><small>{{ visibleEvents.length }} {{ visibleEvents.length === 1 ? 'line' : 'lines' }}</small></header>
    <pre ref="output" aria-live="polite"><code v-for="event in visibleEvents" :key="event.id"><span>{{ String(event.id).padStart(3, '0') }}</span> {{ event.text }}<template v-if="event.percent != null"> · {{ event.percent }}%</template>
</code></pre>
  </section>
</template>

<style scoped>
.log-viewer pre code { color: #e5eee9; font-size: .79rem; white-space: pre-wrap; overflow-wrap: anywhere; }
.log-viewer code span, .log-viewer header small { color: #a0b0a9; }
.log-viewer header { flex-wrap: wrap; font-size: .69rem; }
.runway-evidence .log-viewer pre { max-height: clamp(9rem, 27vh, 18rem); }
</style>
