<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import { useLocalStorage } from '@vueuse/core'
import { activityColumns, activityReadout, type ActivityWindow } from '../../utils/navigation'
import StudioIcon from './StudioIcon.vue'

const props = defineProps<{
  activity: ActivityWindow | undefined
  unavailable: boolean
  workspaceId: string | undefined
}>()
defineEmits<{ retry: [] }>()
const range = useLocalStorage('couchfusion.sidebar.minutes', 60)
const minutes = computed(() => range.value === 30 ? 30 : 60)
const columns = computed(() => activityColumns(props.activity?.buckets ?? Array<number>(48).fill(0), minutes.value))
const total = computed(() => columns.value.reduce((sum, count) => sum + count, 0))
const running = computed(() => Object.keys(props.activity?.running ?? {}).length)
const selected = ref(23)
const hovering = ref(false)
const focused = ref(false)
const showValue = computed(() => hovering.value || focused.value)
const period = computed(() => activityReadout(minutes.value, selected.value))
const count = computed(() => eventCount(columns.value[selected.value] ?? 0))
const scale = computed(() => Math.max(6, ...columns.value))

function eventCount(value: number, prefix = '') {
  return `${value} ${prefix}event${value === 1 ? '' : 's'}`
}

function reset() {
  selected.value = 23
  hovering.value = false
}

watch([minutes, () => props.workspaceId], reset)

function point(event: PointerEvent) {
  const box = (event.currentTarget as HTMLElement).getBoundingClientRect()
  selected.value = Math.max(0, Math.min(23, Math.floor((event.clientX - box.left) * 24 / box.width)))
  hovering.value = true
}

function step(event: KeyboardEvent) {
  switch (event.key) {
    case 'ArrowLeft':
    case 'ArrowDown': selected.value = Math.max(0, selected.value - 1); break
    case 'ArrowRight':
    case 'ArrowUp': selected.value = Math.min(23, selected.value + 1); break
    case 'Home': selected.value = 0; break
    case 'End': selected.value = 23; break
    default: return
  }
  event.preventDefault()
}
</script>

<template>
  <section class="studio-chart" aria-label="Session activity">
    <div class="studio-chart__heading">
      <NuxtLink class="studio-chart__title" to="/activity" aria-label="Activity">
        <StudioIcon name="activity" /> Activity
        <span v-if="running" class="studio-live"><i />{{ running }} running</span>
      </NuxtLink>
      <label class="studio-period">
        <select v-model.number="range" aria-label="Session activity time range">
          <option :value="30">30 min</option>
          <option :value="60">60 min</option>
        </select>
        <StudioIcon name="down" :size="13" />
      </label>
    </div>
    <div v-if="unavailable" class="studio-chart__error">
      Activity unavailable <button type="button" @click="$emit('retry')">Retry</button>
    </div>
    <template v-else>
      <div class="studio-matrix" role="slider" :tabindex="activity ? 0 : -1"
        :aria-label="activity ? eventCount(total, 'session ') + ' in the last ' + minutes + ' minutes' : 'Activity unavailable'"
        :aria-disabled="!activity" aria-valuemin="1" aria-valuemax="24" :aria-valuenow="selected + 1"
        :aria-valuetext="activity ? period + ', ' + count : 'Unavailable'"
        @pointermove="point" @pointerdown="point" @pointerleave="reset"
        @focus="focused = true" @blur="focused = false; reset()" @keydown="step">
        <span v-for="(n, i) in columns" :key="i" aria-hidden="true" :class="{ point: activity && showValue && selected === i }">
          <i v-for="row in 6" :key="row" :class="{ lit: 6 - row < Math.ceil(6 * n / scale) }" />
        </span>
      </div>
      <div class="studio-axis" aria-hidden="true">
        <template v-if="activity && showValue"><span>{{ period }}</span><strong>{{ count }}</strong></template>
        <template v-else><span>−{{ minutes }}m</span><span>−{{ minutes / 2 }}m</span><span>Now</span></template>
      </div>
    </template>
  </section>
</template>
