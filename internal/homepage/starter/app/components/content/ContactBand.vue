<script lang="ts">
export const builderComponentMeta = { category: 'contact', description: 'Finish with a contact address, a prefilled email subject and a return link.' }
export const builderFieldMeta = {
  palette: { type: 'select', options: [{ label: 'Forest', value: 'forest' }, { label: 'Clay', value: 'clay' }, { label: 'Ink', value: 'ink' }] },
  heading: { localized: true }, text: { localized: true },
  email: { ui: { focusGroup: 'contact' } },
  subject: { localized: true, ui: { focusGroup: 'contact' } },
  actionLabel: { localized: true, ui: { focusGroup: 'contact' } },
  returnLabel: { localized: true, ui: { focusGroup: 'return' } }, returnHref: { ui: { focusGroup: 'return' } },
}
</script>

<script setup lang="ts">
import { computed } from 'vue'
import { useLanding } from '../../composables/useLanding'

type TextAreaString = string

// Props
const props = withDefaults(defineProps<{
  heading?: TextAreaString
  text?: TextAreaString
  email?: string
  subject?: string
  actionLabel?: string
  returnLabel?: string
  returnHref?: string
  palette?: string
  inverted?: boolean
  anchor?: string
}>(), {
  heading: 'Get in touch', text: '', email: '', subject: '', actionLabel: 'Email us',
  returnLabel: 'Back to top', returnHref: '#top', palette: 'forest', inverted: false, anchor: 'contact',
})

// Composables
const { field, destination } = useLanding()
const address = computed(() => {
  const email = props.email.trim()
  if (!/^[^\s@?&#]+@[^\s@?&#]+$/.test(email)) return undefined
  return 'mailto:' + email + (props.subject ? '?subject=' + encodeURIComponent(props.subject) : '')
})
</script>

<template>
  <footer :id="anchor || undefined" class="landing-block contact" :data-palette="palette" :class="{ 'is-inverted': inverted }">
    <div class="lp-frame">
      <h2 class="lp-title lp-enter" :data-prop-id="field('heading')">{{ heading }}</h2>
      <p v-if="text" class="lp-text" :data-prop-id="field('text')">{{ text }}</p>
      <a v-if="actionLabel && address" :href="address" class="ts-button" :data-prop-id="field('email')">
        <span :data-prop-id="field('actionLabel')">{{ actionLabel }}</span>
        <span aria-hidden="true">↗</span>
      </a>
      <div v-if="email || returnLabel" class="base">
        <a v-if="email" :href="address" class="lp-link" :data-prop-id="field('email')">{{ email }}</a>
        <a v-if="returnLabel && destination(returnHref)" :href="destination(returnHref)" class="lp-link back" :data-prop-id="field('returnHref')">
          <span :data-prop-id="field('returnLabel')">{{ returnLabel }}</span>
          <span aria-hidden="true">↑</span>
        </a>
      </div>
    </div>
  </footer>
</template>

<style scoped>
.lp-frame { padding-bottom: clamp(1.7rem, 3cqi, 3rem); }
.lp-title { font-size: clamp(3.2rem, 8.5cqi, 9.5rem); }
.lp-text { margin-top: 1.65rem; }
.ts-button { margin-top: 2.1rem; }
.base { display: flex; justify-content: space-between; align-items: center; flex-wrap: wrap; gap: .75rem; margin-top: var(--space); padding-top: 1rem; border-top: 1px solid; }
.back { margin-left: auto; gap: .5em; }
[data-palette="forest"] .lp-frame { text-align: center; }
[data-palette="forest"] .lp-text { margin-inline: auto; }
[data-palette="ink"]:not(.is-inverted) { background: var(--accent); }
[data-palette="ink"] .lp-title { font-size: clamp(4.5rem, 13.4cqi, 15rem); }
[data-palette="clay"].is-inverted .ts-button { background: var(--accent); }
@container (max-width: 24rem) {
  [data-palette="forest"] .lp-title { font-size: 13cqi; }
}
@media (prefers-reduced-motion: no-preference) {
  .ts-button span[aria-hidden] { transition: transform .24s; }
  .ts-button:is(:hover, :focus-visible) span[aria-hidden] { transform: translate(.18em, -.18em); }
}
</style>
