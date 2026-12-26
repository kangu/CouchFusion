<script lang="ts">
export const builderComponentMeta = { category: 'navigation', description: 'A wordmark, section links and an optional action over a cover or on solid paper.' }
export const builderFieldMeta = {
  palette: { type: 'select', options: [{ label: 'Forest', value: 'forest' }, { label: 'Clay', value: 'clay' }, { label: 'Ink', value: 'ink' }] },
  'links.label': { localized: true },
  brand: { ui: { focusGroup: 'home' } }, brandHref: { ui: { focusGroup: 'home' } },
  menuLabel: { localized: true }, closeLabel: { localized: true }, navigationLabel: { localized: true },
  actionLabel: { localized: true, ui: { focusGroup: 'action' } },
  actionHref: { ui: { focusGroup: 'action' } },
}
</script>

<script setup lang="ts">
import { ref, useId } from 'vue'
import { useLanding } from '../../composables/useLanding'

// Props
withDefaults(defineProps<{
  brand?: string
  brandHref?: string
  navigationLabel?: string
  menuLabel?: string
  closeLabel?: string
  links?: { label: string; href: string }[]
  actionLabel?: string
  actionHref?: string
  palette?: string
  overlay?: boolean
}>(), {
  brand: 'Your studio', brandHref: '#top', navigationLabel: 'Main', menuLabel: 'Menu', closeLabel: 'Close',
  links: () => [{ label: 'Contact', href: '#contact' }],
  actionLabel: '', actionHref: '', palette: 'forest', overlay: false,
})

// Composables
const { field, destination, isInlinePreview } = useLanding()
const menuId = useId()

// Local data
const expanded = ref(false)
const toggle = ref<HTMLButtonElement>()

/** Return focus when the menu is dismissed from a link. */
function dismiss() {
  if (expanded.value) toggle.value?.focus()
  expanded.value = false
}

function onFocusOut(event: FocusEvent) {
  if (event.currentTarget instanceof HTMLElement && !event.currentTarget.contains(event.relatedTarget as Node | null)) {
    expanded.value = false
  }
}
</script>

<template>
  <header class="landing-block masthead" :data-palette="palette" :class="{ overlay }"
    @keydown.esc="dismiss" @focusout="onFocusOut">
    <nav :aria-label="navigationLabel">
      <a :href="destination(brandHref)" class="brand" :data-prop-id="field('brandHref')" @click="expanded = false">
        <span :data-prop-id="field('brand')">{{ brand }}</span>
      </a>
      <button v-if="links.length" ref="toggle" type="button" class="menu" :aria-controls="menuId" :aria-expanded="expanded"
        :data-prop-id="field(expanded ? 'closeLabel' : 'menuLabel')" @click="expanded = !expanded">
        {{ expanded ? closeLabel : menuLabel }}
        <span v-if="isInlinePreview" data-inline-preview-interactive="true" aria-hidden="true">⌄</span>
      </button>
      <div :id="menuId" class="links" :class="{ expanded }">
        <a v-for="(link, i) in links" :key="i" :href="destination(link.href)" :data-prop-id="field(`links.${i}.href`)" @click="expanded = false">
          <span :data-prop-id="field(`links.${i}.label`)">{{ link.label }}</span>
        </a>
      </div>
      <a v-if="actionLabel && destination(actionHref)" class="action" :href="destination(actionHref)" :data-prop-id="field('actionHref')" @click="expanded = false">
        <span :data-prop-id="field('actionLabel')">{{ actionLabel }}</span>
      </a>
    </nav>
  </header>
</template>

<style scoped>
.masthead { position: relative; z-index: 3; }
.overlay { color: #fff; background: transparent; height: 0; }
nav {
  position: relative;
  display: flex;
  align-items: center;
  gap: clamp(1.4rem, 4cqi, 5rem);
  max-width: var(--measure);
  margin-inline: auto;
  padding: clamp(1rem, 2cqi, 2rem) var(--gutter);
}
.brand {
  margin-right: auto;
  font: var(--weight) clamp(1.9rem, 3.1cqi, 3.25rem)/1 var(--display);
  letter-spacing: -.065em;
}
.links { display: flex; align-items: center; gap: clamp(1.5rem, 3cqi, 3rem); }
.links a, .menu, .action {
  display: flex;
  align-items: center;
  min-height: 2.75rem;
  font-size: 1rem;
  font-weight: 500;
}
.action { border: 1px solid currentColor; border-radius: var(--button-radius); padding: .48rem 1.25rem; }
.links a:hover, .menu:hover, .action:hover { text-decoration: underline; text-underline-offset: .27em; }
.menu { display: none; }
@container (max-width: 46rem) {
  nav { gap: .9rem; }
  .menu { display: flex; text-decoration: underline; text-underline-offset: .27em; }
  .links { display: none; }
  .links.expanded {
    display: grid;
    gap: .3rem;
    position: absolute;
    top: 100%;
    right: var(--gutter);
    left: var(--gutter);
    padding: .75rem 1.4rem;
    color: var(--ink);
    background: var(--paper);
    box-shadow: 0 14px 35px #18181526;
  }
  .action { font-size: .9rem; padding: .4rem .8rem; }
}
@container (max-width: 24rem) {
  .brand { font-size: 1.56rem; }
  nav { gap: .75rem; }
  .action { font-size: .82rem; padding-inline: .5rem; }
}
</style>
