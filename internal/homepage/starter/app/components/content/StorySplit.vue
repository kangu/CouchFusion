<script lang="ts">
export const builderComponentMeta = { category: 'content', description: 'Pair a photograph with a caption and a short story. Reverse the layout or the colours.' }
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
  imageLeft?: boolean
  palette?: string
  inverted?: boolean
  anchor?: string
}>(), {
  heading: 'Behind the scenes', text: '', caption: '', image: '', imageAlt: '', imageLeft: false,
  palette: 'forest', inverted: false, anchor: '',
})

// Composables
const { field, picture } = useLanding()
</script>

<template>
  <section :id="anchor || undefined" class="landing-block split" :data-palette="palette"
    :class="{ 'is-inverted': inverted, reverse: imageLeft }">
    <div class="lp-frame">
      <div class="story lp-enter">
        <h2 class="lp-title" :data-prop-id="field('heading')">{{ heading }}</h2>
        <p v-if="caption" class="lp-caption" :data-prop-id="field('caption')">{{ caption }}</p>
        <p v-if="text" class="lp-text" :data-prop-id="field('text')">{{ text }}</p>
      </div>
      <img v-if="image" :src="picture(image)" :alt="imageAlt" :data-prop-id="field('image')" loading="lazy" decoding="async">
    </div>
  </section>
</template>

<style scoped>
.lp-frame { display: flex; align-items: center; justify-content: space-between; gap: var(--gutter); }
.reverse .lp-frame { flex-direction: row-reverse; }
.story { flex: 1 1 0; min-width: 0; }
.story:only-child { max-width: 63rem; }
.lp-caption { margin-top: .9rem; }
.lp-text { margin-top: clamp(1.3rem, 3cqi, 3.2rem); }
.split img { width: 49%; aspect-ratio: 1.04; }
[data-palette="forest"] .story { padding-inline: 3cqi; }
[data-palette="forest"] img { aspect-ratio: 1.2; }
[data-palette="clay"] img { border-radius: 2cqi; aspect-ratio: 1; }
[data-palette="ink"] .lp-frame { align-items: flex-start; padding-block: clamp(2.5rem, 5cqi, 5.5rem); }
[data-palette="ink"] img { width: 59%; aspect-ratio: 1.26; }
[data-palette="ink"] .story { border-top: 2px solid currentColor; padding-top: 1.5rem; }
@container (max-width: 49rem) {
  .split .lp-frame { flex-direction: column; align-items: stretch; gap: 2rem; }
  .split .lp-frame img { width: 100%; aspect-ratio: 1.22; }
  .split .story { padding-inline: 0; flex: auto; }
}
</style>
