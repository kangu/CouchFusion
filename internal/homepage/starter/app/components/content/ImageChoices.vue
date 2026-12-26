<script lang="ts">
export const builderComponentMeta = { category: 'gallery', description: 'Compare options with photographs, optional colour samples and a short description.' }
export const builderFieldMeta = {
  palette: { type: 'select', options: [{ label: 'Forest', value: 'forest' }, { label: 'Clay', value: 'clay' }, { label: 'Ink', value: 'ink' }] },
  heading: { localized: true },
  'items.label': { localized: true }, 'items.detail': { localized: true }, 'items.text': { localized: true },
  'items.image': { description: 'Local image path or ImageKit URL', ui: { component: 'ContentImageField', starterGallery: true, folder: 'content-editor' } }, 'items.imageAlt': { localized: true },
  'items.swatch': { label: 'Swatch colour (optional hex)' },
}
</script>

<script setup lang="ts">
import { computed, ref } from 'vue'
import { useLanding } from '../../composables/useLanding'

type TextAreaString = string

// Props
const props = withDefaults(defineProps<{
  heading?: TextAreaString
  items?: { label: string; image: string; imageAlt: string; swatch?: string; detail: string; text: TextAreaString }[]
  palette?: string
  inverted?: boolean
  anchor?: string
}>(), {
  heading: 'Explore the collection',
  items: () => [
    { label: 'First option', image: '', imageAlt: '', swatch: '', detail: '', text: '' },
    { label: 'Second option', image: '', imageAlt: '', swatch: '', detail: '', text: '' },
  ],
  palette: 'forest', inverted: false, anchor: '',
})

// Composables
const { field, picture, isInlinePreview } = useLanding()

// Local data
const selected = ref(0)
const active = computed(() => Math.min(selected.value, props.items.length - 1))
</script>

<template>
  <section :id="anchor || undefined" class="landing-block compare" :data-palette="palette" :class="{ 'is-inverted': inverted }">
    <div class="lp-frame">
      <div class="body">
        <h2 class="lp-title" :data-prop-id="field('heading')">{{ heading }}</h2>
        <div class="options" role="group" :aria-label="heading">
          <button v-for="(item, i) in items" :key="i" type="button" :aria-pressed="active === i"
            :data-prop-id="field(`items.${i}.label`)" @click="selected = i">
            <span v-if="item.swatch" class="swatch" :style="{ backgroundColor: item.swatch }" :data-prop-id="field(`items.${i}.swatch`)"></span>
            {{ item.label }}
            <span v-if="isInlinePreview" data-inline-preview-interactive="true" aria-hidden="true" class="show">↗</span>
          </button>
        </div>
        <div class="details" aria-live="polite">
          <div v-for="(item, i) in items" :key="i" :aria-hidden="i !== active">
            <h3 v-if="item.detail" :data-prop-id="field(`items.${i}.detail`)">{{ item.detail }}</h3>
            <p v-if="item.text" class="lp-text" :data-prop-id="field(`items.${i}.text`)">{{ item.text }}</p>
          </div>
        </div>
      </div>
      <div v-if="items[active]?.image" class="pictures">
        <template v-for="(item, i) in items" :key="i">
          <img v-if="item.image" :src="picture(item.image, 'image', item)" :alt="item.imageAlt"
            :aria-hidden="i !== active" :data-prop-id="field(`items.${i}.image`)" loading="lazy" decoding="async">
        </template>
      </div>
    </div>
  </section>
</template>

<style scoped>
.lp-frame { display: flex; align-items: center; flex-direction: row-reverse; gap: calc(var(--gutter) * 1.4); }
.body { flex: 1 1 0; min-width: 0; }
.pictures { width: 52%; aspect-ratio: 1.14; position: relative; overflow: hidden; }
.pictures img { position: absolute; inset: 0; height: 100%; }
[data-palette="clay"] .pictures { border-radius: 2cqi; aspect-ratio: 1.07; }
.options { display: flex; flex-wrap: wrap; gap: .5rem 1.4rem; margin-block: clamp(1.6rem, 3cqi, 3rem); }
.options button {
  display: inline-flex;
  flex-wrap: wrap;
  align-items: center;
  gap: .55rem;
  font-size: clamp(1.09rem, 1.6cqi, 1.5rem);
  min-height: 3rem;
  border-bottom: 2px solid transparent;
}
.options button[aria-pressed="true"] { border-color: currentColor; }
.options button:hover { border-color: color-mix(in srgb, currentColor 50%, transparent); }
.show { padding: .3rem; }
.swatch { width: 1.2em; aspect-ratio: 1; border-radius: 50%; box-shadow: inset 0 0 0 1px #0002; }
.details { display: grid; }
.details > div { grid-area: 1/1; }
.details h3 { font-size: clamp(1.12rem, 1.8cqi, 1.65rem); font-weight: 620; margin-bottom: .7rem; }
.details > div[aria-hidden="true"] { visibility: hidden; }
.pictures img[aria-hidden="true"] { opacity: 0; pointer-events: none; }
@container (max-width: 54rem) {
  .compare .lp-frame { flex-direction: column; align-items: stretch; gap: 1.65rem; }
  .compare .pictures { width: 100%; aspect-ratio: 1.26; }
  .body { display: contents; }
  .options { margin-block: 0; }
  .details { order: 2; }
}
@media (prefers-reduced-motion: no-preference) {
  .pictures img { transition: opacity .42s ease, transform .6s cubic-bezier(.15,.55,.18,1); }
  .pictures img[aria-hidden="true"] { transform: scale(1.04); }
  .details > div[aria-hidden="false"] { animation: lp-rise .4s ease-out; }
  .options button { transition: border-color .2s; }
}
</style>
