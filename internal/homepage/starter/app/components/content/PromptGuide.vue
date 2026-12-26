<script lang="ts">
export const builderComponentMeta = { category: 'content', description: 'A removable guide with copyable prompts tailored to your page.' }
export const builderFieldMeta = {
  palette: { type: 'select', options: [{ label: 'Forest', value: 'forest' }, { label: 'Clay', value: 'clay' }, { label: 'Ink', value: 'ink' }] },
  heading: { localized: true }, text: { localized: true },
  'items.label': { localized: true }, 'items.prompt': { localized: true },
  copyLabel: { localized: true, ui: { focusGroup: 'copy' } },
  copiedLabel: { localized: true, ui: { focusGroup: 'copy' } },
  fallbackLabel: { localized: true, ui: { focusGroup: 'copy' } },
}
</script>

<script setup lang="ts">
import { onBeforeUnmount, ref } from 'vue'
import { useLanding } from '../../composables/useLanding'

type TextAreaString = string

// Props
withDefaults(defineProps<{
  heading?: TextAreaString
  text?: TextAreaString
  items?: { label: string; prompt: TextAreaString }[]
  copyLabel?: string
  copiedLabel?: string
  fallbackLabel?: string
  palette?: string
  inverted?: boolean
  anchor?: string
}>(), {
  heading: 'Make this page yours',
  text: 'Copy a prompt into your AI assistant and replace the words in brackets. Remove this guide in Builder when you’re ready.',
  items: () => [{ label: 'Rewrite the headline', prompt: 'Write three headlines for [my business]. Keep each under six words.' }],
  copyLabel: 'Copy prompt', copiedLabel: 'Copied', fallbackLabel: 'Select and copy the prompt above',
  palette: 'forest', inverted: false, anchor: '',
})

// Composables
const { field } = useLanding()

// Local data
const feedback = ref<{ index: number; copied: boolean }>()
let clear: ReturnType<typeof setTimeout>
onBeforeUnmount(() => clearTimeout(clear))

async function copy(index: number, prompt: string) {
  // Clipboard access may be unavailable on non-HTTPS development hosts.
  try {
    await navigator.clipboard.writeText(prompt)
    feedback.value = { index, copied: true }
  } catch {
    feedback.value = { index, copied: false }
  }
  clearTimeout(clear)
  clear = setTimeout(() => { feedback.value = undefined }, 3200)
}
</script>

<template>
  <section :id="anchor || undefined" class="landing-block guide" :data-palette="palette" :class="{ 'is-inverted': inverted }">
    <div class="lp-frame">
      <div class="intro">
        <h2 class="lp-title" :data-prop-id="field('heading')">{{ heading }}</h2>
        <p v-if="text" class="lp-text" :data-prop-id="field('text')">{{ text }}</p>
      </div>
      <ul class="prompts">
        <li v-for="(item, i) in items" :key="i">
          <h3 :data-prop-id="field(`items.${i}.label`)">{{ item.label }}</h3>
          <p class="lp-text" :data-prop-id="field(`items.${i}.prompt`)">{{ item.prompt }}</p>
          <button v-if="item.prompt" type="button" class="lp-link" :aria-label="[copyLabel, item.label].join(' — ')"
            :data-prop-id="field('copyLabel')" @click="copy(i, item.prompt)">
            <svg width="18" height="18" viewBox="0 0 20 20" fill="none" stroke="currentColor" stroke-width="1.5" aria-hidden="true">
              <rect x="7" y="6" width="10" height="12" rx="1"/><path d="M12 4V2H3v11h2"/>
            </svg>
            {{ copyLabel }}
          </button>
          <span role="status">
            <span v-if="feedback?.index === i" :data-prop-id="field(feedback.copied ? 'copiedLabel' : 'fallbackLabel')">
              {{ feedback.copied ? copiedLabel : fallbackLabel }}
            </span>
          </span>
        </li>
      </ul>
    </div>
  </section>
</template>

<style scoped>
.guide { background: color-mix(in srgb, var(--accent) 23%, var(--bg)); }
.guide.is-inverted { background: var(--bg); }
[data-palette="ink"] .lp-title { letter-spacing: -.024em; }
.lp-frame { display: grid; grid-template-columns: minmax(0, .85fr) minmax(0, 1fr); gap: var(--gutter); }
.intro .lp-text { margin-top: 1.75rem; max-width: 37ch; }
.prompts { list-style: none; }
li { padding-top: 1.35rem; border-top: 1px solid; }
li + li { margin-top: 1.25rem; }
h3 { font-weight: 620; font-size: clamp(1.3rem, 2cqi, 2rem); letter-spacing: -.04em; line-height: 1.2; }
.prompts p { margin-block: .8rem .35rem; max-width: 48ch; user-select: all; }
.lp-link { gap: .6rem; }
[role="status"] { margin-left: 1rem; }
@container (max-width: 52rem) {
  .lp-frame { grid-template-columns: 1fr; gap: 2.2rem; }
}
</style>
