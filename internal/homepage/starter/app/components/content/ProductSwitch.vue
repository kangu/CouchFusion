<script lang="ts">
export const builderComponentMeta = { category: 'hero', description: 'Show two views of one product with a reversible switch.' }
export const builderFieldMeta = {
  heading: { localized: true }, text: { localized: true },
  image: { description: 'Local image path or ImageKit URL', ui: { component: 'ContentImageField', starterGallery: true, folder: 'content-editor', focusGroup: 'first' } },
  imageAlt: { localized: true, ui: { focusGroup: 'first' } },
  alternateImage: { description: 'Local image path or ImageKit URL', ui: { component: 'ContentImageField', starterGallery: true, folder: 'content-editor', focusGroup: 'second' } },
  alternateAlt: { localized: true, ui: { focusGroup: 'second' } },
  firstLabel: { localized: true }, secondLabel: { localized: true },
  actionLabel: { localized: true, ui: { focusGroup: 'action' } },
  actionHref: { ui: { focusGroup: 'action' } },
}
</script>

<script setup lang="ts">
import { ref, watch } from 'vue'
import { useLanding } from '../../composables/useLanding'

type TextAreaString = string

// Props
const props = withDefaults(defineProps<{
  heading?: TextAreaString
  text?: TextAreaString
  image?: string
  imageAlt?: string
  alternateImage?: string
  alternateAlt?: string
  firstLabel?: string
  secondLabel?: string
  actionLabel?: string
  actionHref?: string
}>(), {
  heading: 'One object, two views', text: '', image: '', imageAlt: '', alternateImage: '', alternateAlt: '',
  firstLabel: 'See the other view', secondLabel: 'Show original', actionLabel: '', actionHref: '',
})

// Composables
const { field, picture, destination, isInlinePreview } = useLanding()

// Local data
const alternate = ref(false)
watch(() => [props.image, props.alternateImage], ([first, second]) => {
  if (!first || !second) alternate.value = false
})
</script>

<template>
  <section id="top" class="landing-block product" data-palette="clay" :class="{ 'is-inverted': alternate }">
    <div class="stage">
      <div v-if="image" class="views" aria-live="polite">
        <img :src="picture(image)" :alt="imageAlt" :aria-hidden="alternate" :data-prop-id="field('image')" fetchpriority="high">
        <img v-if="alternateImage" :src="picture(alternateImage, 'alternateImage')" :alt="alternateAlt" :aria-hidden="!alternate"
          :data-prop-id="field('alternateImage')">
      </div>
      <div class="copy">
        <h1 class="lp-title" :data-prop-id="field('heading')">{{ heading }}</h1>
        <p v-if="text" class="lp-text" :data-prop-id="field('text')">{{ text }}</p>
        <div class="actions">
          <button v-if="image && alternateImage" class="ts-button" type="button" :data-prop-id="field(alternate ? 'secondLabel' : 'firstLabel')" @click="alternate = !alternate">
            <span class="switch" aria-hidden="true" :data-inline-preview-interactive="isInlinePreview || undefined"></span>
            {{ alternate ? secondLabel : firstLabel }}
          </button>
          <a v-if="actionLabel && destination(actionHref)" class="lp-link" :href="destination(actionHref)" :data-prop-id="field('actionHref')">
            <span :data-prop-id="field('actionLabel')">{{ actionLabel }}</span>
          </a>
        </div>
      </div>
    </div>
  </section>
</template>

<style scoped>
.product { scroll-margin-block-start: 7rem; }
.stage { display: grid; grid-template-columns: 1.12fr 1fr; align-items: center; max-width: 115rem; margin-inline: auto; }
.views {
  display: grid;
  grid-template-areas: "image";
  align-self: stretch;
  min-height: clamp(48cqi, 78svh, 60cqi);
  background: #e8cfb5;
  overflow: hidden;
}
.views img { grid-area: image; min-height: 100%; height: 0; object-position: center; }
.views img[aria-hidden="true"] { opacity: 0; pointer-events: none; }
.views img:first-child { opacity: 1; }
.copy { padding: clamp(3rem, 6cqi, 7rem) var(--gutter); }
.copy:only-child { grid-column: 1/-1; }
.product .lp-title {
  font-size: clamp(2.85rem, 6.35cqi, 8rem);
  line-height: .96;
  text-wrap: initial;
}
.product .lp-text { max-width: 34ch; margin-top: 1.65rem; }
.actions { display: flex; align-items: center; flex-wrap: wrap; gap: .75rem 1.85rem; margin-top: 2.4rem; }
.product .ts-button { padding-inline: 1.25rem; }
.switch {
  display: flex;
  align-items: center;
  width: 2.25rem;
  height: 1.28rem;
  padding: .18rem;
  border-radius: 2rem;
  background: #f9f2e16b;
}
.switch::after { content: ''; width: .92rem; height: .92rem; border-radius: 50%; background: var(--paper); }
.is-inverted .switch { background: #dd3b10; }
.is-inverted .switch::after { transform: translateX(.97rem); }
@container (max-width: 46rem) {
  .stage { display: flex; flex-direction: column; align-items: stretch; }
  .views { min-height: 0; height: clamp(86cqi, 49svh, 99cqi); }
  .copy { padding-block: 2.4rem 3.25rem; }
  .product .lp-title { font-size: clamp(3rem, 10.8cqi, 5.2rem); white-space: normal; }
  .product .lp-text { margin-top: 1rem; }
  .actions { margin-top: 1.5rem; }
}
@media (prefers-reduced-motion: no-preference) {
  .product { transition: color .33s, background-color .43s; }
  .views img { transition: opacity .42s cubic-bezier(.22,.6,.22,1); }
  .switch::after { transition: transform .24s cubic-bezier(.16,.68,.31,1.35); }
  .copy .lp-title { animation: lp-rise .52s cubic-bezier(.16,.76,.32,1) backwards; }
  .views { animation: arrive .8s cubic-bezier(.18,.72,.24,1) backwards; }
  @keyframes arrive { from { clip-path: inset(0 13% 0 0); } to { clip-path: inset(0); } }
}
</style>
