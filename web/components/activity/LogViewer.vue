<script setup lang="ts">
import { computed } from 'vue'
import type { ActivityEvent } from '../../types/api'
const props = withDefaults(defineProps<{ events: ActivityEvent[]; connected?: boolean; complete?: boolean; limit?: number }>(), { connected: true, limit: 500 })
const visibleEvents = computed(() => props.events.slice(-props.limit))
</script>

<template>
  <section class="log-viewer" aria-label="Activity log">
    <header><span v-if="!complete" class="signal" :class="{ 'signal--waiting': !connected }" /><strong>{{ complete ? 'Final output' : connected ? 'Live output' : 'Reconnecting' }}</strong><small>{{ visibleEvents.length }} {{ visibleEvents.length === 1 ? 'line' : 'lines' }}</small></header>
    <pre aria-live="polite"><code v-for="event in visibleEvents" :key="event.id"><span>{{ String(event.id).padStart(3, '0') }}</span> {{ event.text }}
</code></pre>
  </section>
</template>

<style scoped>
.log-viewer pre code { color: #e5eee9; font-size: .79rem; white-space: pre-wrap; overflow-wrap: anywhere; }
.log-viewer code span, .log-viewer header small { color: #a0b0a9; }
.log-viewer header { flex-wrap: wrap; font-size: .69rem; }
</style>
