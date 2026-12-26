<script lang="ts">
export const builderComponentMeta = { category: 'content', description: 'A large editorial statement and a short supporting paragraph.' }
export const builderFieldMeta = {
  palette: { type: 'select', options: [{ label: 'Forest', value: 'forest' }, { label: 'Clay', value: 'clay' }, { label: 'Ink', value: 'ink' }] },
  heading: { localized: true }, text: { localized: true },
}
</script>

<script setup lang="ts">
import { useLanding } from '../../composables/useLanding'

type TextAreaString = string

// Props
withDefaults(defineProps<{
  heading?: TextAreaString
  text?: TextAreaString
  palette?: string
  inverted?: boolean
  anchor?: string
}>(), {
  heading: 'What we believe', text: '',
  palette: 'forest', inverted: false, anchor: '',
})

// Composables
const { field } = useLanding()
</script>

<template>
  <section :id="anchor || undefined" class="landing-block statement" :data-palette="palette" :class="{ 'is-inverted': inverted }">
    <div class="lp-frame lp-enter">
      <h2 class="lp-title" :data-prop-id="field('heading')">{{ heading }}</h2>
      <p v-if="text" class="lp-text" :data-prop-id="field('text')">{{ text }}</p>
    </div>
  </section>
</template>

<style scoped>
.lp-title { max-width: 18ch; font-size: clamp(2.65rem, 6.4cqi, 6.75rem); }
.lp-text { margin-top: clamp(1.5rem, 3.2cqi, 3rem); }
[data-palette="forest"] .lp-frame { text-align: center; padding-bottom: 0; }
[data-palette="forest"] :is(.lp-title, .lp-text) { margin-inline: auto; }
[data-palette="forest"] .lp-text { max-width: 49ch; }
[data-palette="ink"] .lp-title { font-size: clamp(3.25rem, 10.2cqi, 11rem); max-width: 15ch; letter-spacing: -.026em; }
[data-palette="ink"].is-inverted .lp-title { color: var(--accent); }
[data-palette="ink"] .lp-text { margin-left: auto; }
</style>
