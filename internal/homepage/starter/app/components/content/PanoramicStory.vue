<script lang="ts">
export const builderComponentMeta = { category: 'content', description: 'A wide image with an inset story or a separate project caption.' }
export const builderFieldMeta = {
  palette: { type: 'select', options: [{ label: 'Forest', value: 'forest' }, { label: 'Clay', value: 'clay' }, { label: 'Ink', value: 'ink' }] },
  heading: { localized: true }, text: { localized: true }, caption: { localized: true },
  image: { description: 'Local image path or ImageKit URL', ui: { component: 'ContentImageField', starterGallery: true, folder: 'content-editor', focusGroup: 'photo' } },
  imageAlt: { localized: true, ui: { focusGroup: 'photo' } },
}
</script>

<script setup lang="ts">
import { useLanding } from '../../composables/useLanding'

type TextAreaString = string

// Props
withDefaults(defineProps<{
  heading?: TextAreaString
  text?: TextAreaString
  caption?: string
  image?: string
  imageAlt?: string
  palette?: string
  anchor?: string
}>(), {
  heading: 'A closer look', text: '', caption: '', image: '', imageAlt: '', palette: 'forest', anchor: '',
})

// Composables
const { field, picture } = useLanding()
</script>

<template>
  <section :id="anchor || undefined" class="landing-block panorama" :data-palette="palette" :class="{ overlay: palette !== 'ink' }">
    <img v-if="image" :src="picture(image)" :alt="imageAlt" :data-prop-id="field('image')" loading="lazy" decoding="async">
    <div class="lp-frame">
      <div class="lp-enter">
        <h2 class="lp-title" :data-prop-id="field('heading')">{{ heading }}</h2>
        <p v-if="caption" class="lp-caption" :data-prop-id="field('caption')">{{ caption }}</p>
      </div>
      <p v-if="text" class="lp-text lp-enter" :data-prop-id="field('text')">{{ text }}</p>
    </div>
  </section>
</template>

<style scoped>
.panorama { isolation: isolate; position: relative; }
.panorama img { aspect-ratio: 2.1; }
.lp-frame { display: flex; justify-content: space-between; align-items: start; gap: var(--gutter); }
.lp-text { max-width: 37ch; }
.lp-caption { margin-top: .8rem; }
[data-palette="ink"] .lp-frame { padding-block: 1.8rem var(--space); }
.overlay { color: #fff; background: var(--ink); }
.overlay .lp-frame {
  position: relative;
  min-height: clamp(33rem, 52cqi, 56rem);
  flex-direction: column;
  justify-content: flex-end;
  gap: 1.4rem;
  padding-bottom: clamp(3.25rem, 6cqi, 6rem);
  pointer-events: none;
}
.overlay .lp-frame > * { pointer-events: auto; }
.overlay img, .overlay::after { position: absolute; inset: 0; height: 100%; z-index: -2; }
.overlay::after {
  content: "";
  background: linear-gradient(30deg, #001710cc 0%, #131a1738 48%, transparent 76%);
  pointer-events: none;
  z-index: -1;
}
@container (max-width: 49rem) {
  .lp-frame { flex-direction: column; gap: 1.35rem; }
  .panorama img { aspect-ratio: 1.42; }
  .overlay .lp-frame { min-height: max(35rem, 73svh); }
  .overlay::after { background: linear-gradient(transparent 25%, #000a 91%); }
}
</style>
