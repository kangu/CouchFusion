<script lang="ts">
export const builderComponentMeta = { category: 'content', description: 'Short facts or expandable questions, with individually editable rows.' }
export const builderFieldMeta = {
  palette: { type: 'select', options: [{ label: 'Forest', value: 'forest' }, { label: 'Clay', value: 'clay' }, { label: 'Ink', value: 'ink' }] },
  heading: { localized: true }, 'items.label': { localized: true }, 'items.text': { localized: true },
}
</script>

<script setup lang="ts">
import { useLanding } from '../../composables/useLanding'

type TextAreaString = string

// Props
withDefaults(defineProps<{
  heading?: TextAreaString
  items?: { label: string; text: TextAreaString }[]
  collapsible?: boolean
  palette?: string
  inverted?: boolean
  anchor?: string
}>(), {
  heading: 'Useful details', items: () => [{ label: 'Opening hours', text: 'Monday to Friday, 9am to 5pm.' }],
  collapsible: false,
  palette: 'forest', inverted: false, anchor: '',
})

// Composables
const { field, isInlinePreview } = useLanding()
</script>

<template>
  <section :id="anchor || undefined" class="landing-block rows" :data-palette="palette" :class="{ 'is-inverted': inverted }">
    <div class="lp-frame">
      <h2 class="lp-title lp-enter" :data-prop-id="field('heading')">{{ heading }}</h2>
      <div v-if="collapsible" class="list">
        <details v-for="(item, i) in items" :key="i" :open="isInlinePreview">
          <summary :data-prop-id="field(`items.${i}.label`)">
            {{ item.label }}
            <span aria-hidden="true" :data-inline-preview-interactive="isInlinePreview || undefined"></span>
          </summary>
          <p class="lp-text" :data-prop-id="field(`items.${i}.text`)">{{ item.text }}</p>
        </details>
      </div>
      <dl v-else class="list">
        <div v-for="(item, i) in items" :key="i">
          <dt :data-prop-id="field(`items.${i}.label`)">{{ item.label }}</dt>
          <dd class="lp-text" :data-prop-id="field(`items.${i}.text`)">{{ item.text }}</dd>
        </div>
      </dl>
    </div>
  </section>
</template>

<style scoped>
.lp-frame { display: grid; grid-template-columns: minmax(0, .8fr) minmax(0, 1.2fr); gap: var(--gutter); }
.lp-title { align-self: start; max-width: 13ch; }
.list { border-bottom: 1px solid currentColor; }
.list > * { border-top: 1px solid color-mix(in srgb, currentColor 38%, transparent); }
.list > :first-child { border-color: currentColor; }
.list > div { display: grid; grid-template-columns: minmax(0, 1fr) minmax(0, 2fr); gap: 1rem; padding-block: 1.65rem; }
dt, summary { font-size: clamp(1.2rem, 1.8cqi, 1.75rem); line-height: 1.28; font-weight: 550; letter-spacing: -.03em; }
summary { display: flex; align-items: center; justify-content: space-between; gap: 1rem; padding-block: 1.4rem; list-style: none; }
summary::-webkit-details-marker { display: none; }
summary span { width: 1.5rem; height: 1.5rem; flex-shrink: 0; display: grid; place-items: center; }
summary span::before, summary span::after { content: ''; grid-area: 1/1; width: 1.25rem; height: 2px; background: currentColor; }
summary span::after { transform: rotate(90deg); }
details[open] summary span::after { transform: rotate(0); }
details .lp-text { max-width: 49ch; padding: 0 1.75rem 1.75rem 0; }
@container (max-width: 52rem) {
  .lp-frame { grid-template-columns: 1fr; gap: 2.2rem; }
}
@container (max-width: 32rem) {
  .list > div { grid-template-columns: 1fr; padding-block: 1.2rem; gap: .5rem; }
}
@media (prefers-reduced-motion: no-preference) {
  summary span::after { transition: transform .24s; }
  details[open] p { animation: lp-rise .28s ease-out; }
}
</style>
