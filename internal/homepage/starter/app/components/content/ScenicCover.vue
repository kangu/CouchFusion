<script lang="ts">
export const builderComponentMeta = { category: 'hero', description: 'Full-width photograph with a quiet corner for a title and link.' }
export const builderFieldMeta = {
  heading: { localized: true }, text: { localized: true },
  image: { description: 'Local image path or ImageKit URL', ui: { component: 'ContentImageField', starterGallery: true, folder: 'content-editor', focusGroup: 'cover' } },
  imageAlt: { localized: true, ui: { focusGroup: 'cover' } },
  actionLabel: { localized: true, ui: { focusGroup: 'action' } },
  actionHref: { ui: { focusGroup: 'action' } },
}
</script>

<script setup lang="ts">
import { useLanding } from '../../composables/useLanding'

type TextAreaString = string

// Props
withDefaults(defineProps<{
  heading?: TextAreaString
  text?: TextAreaString
  image?: string
  imageAlt?: string
  actionLabel?: string
  actionHref?: string
}>(), {
  heading: 'A place to stay', text: '', image: '', imageAlt: '', actionLabel: '', actionHref: '',
})

// Composables
const { field, picture, destination } = useLanding()
</script>

<template>
  <section id="top" class="landing-block scenic is-inverted" data-palette="forest">
    <img v-if="image" :src="picture(image)" :alt="imageAlt" :data-prop-id="field('image')" fetchpriority="high">
    <div class="lp-frame">
      <h1 class="lp-title" :data-prop-id="field('heading')">{{ heading }}</h1>
      <p v-if="text" class="lp-text" :data-prop-id="field('text')">{{ text }}</p>
      <a v-if="actionLabel && destination(actionHref)" :href="destination(actionHref)" class="ts-button" :data-prop-id="field('actionHref')">
        <span :data-prop-id="field('actionLabel')">{{ actionLabel }}</span>
      </a>
    </div>
  </section>
</template>

<style scoped>
.scenic { isolation: isolate; position: relative; overflow: hidden; scroll-margin: 0; }
.scenic img, .scenic::after {
  position: absolute;
  inset: 0;
  height: 100%;
  object-position: 66% 50%;
  z-index: -2;
}
.scenic::after {
  content: "";
  z-index: -1;
  background: linear-gradient(180deg, #04191191, transparent 26%, transparent 57%, #051e2154),
              linear-gradient(90deg, #081f2578, transparent 64%);
  pointer-events: none;
}
.scenic .lp-frame {
  pointer-events: none;
  display: flex;
  flex-direction: column;
  align-items: flex-start;
  justify-content: flex-end;
  min-height: clamp(40rem, 94svh, 65rem);
  padding-top: 10rem;
  padding-bottom: clamp(4.5rem, 8cqi, 8.25rem);
}
.scenic .lp-frame > * { pointer-events: auto; }
.scenic .lp-title { font-size: clamp(4.6rem, 9.2cqi, 10.1rem); line-height: .96; letter-spacing: -.066em; }
.scenic .lp-text { margin-top: 1.65rem; max-width: 37ch; }
.scenic .ts-button { margin-top: 2rem; }
@container (min-width: 42rem) and (max-width: 58rem) {
  .scenic::after {
    background: linear-gradient(180deg, #04191191, transparent 26%, transparent 46%, #03191787 79%),
                linear-gradient(90deg, #081f255e, transparent 64%);
  }
}
@container (max-width: 42rem) {
  .scenic .lp-frame { min-height: max(42rem, 93svh); padding-bottom: clamp(2.5rem, 8svh, 5rem); }
  .scenic .lp-title { font-size: clamp(3.55rem, 15.6cqi, 6.5rem); }
  .scenic img { object-position: 69% 50%; }
  .scenic::after { background: linear-gradient(180deg, #0616148c, transparent 32%, #001a1e2b 43%, #001617c2 78%); }
  .scenic .lp-text { margin-top: 1.2rem; max-width: 32ch; }
  .scenic .ts-button { margin-top: 1.5rem; }
}
@media (prefers-reduced-motion: no-preference) {
  .scenic img { animation: settle 1.6s cubic-bezier(.15,.65,.25,1) both; transform-origin: 70% 54%; }
  .scenic .lp-title { animation: lp-rise .7s cubic-bezier(.18,.7,.25,1) backwards; }
  .scenic .lp-text { animation: lp-rise .6s .12s both; }
  @keyframes settle { from { transform: scale(1.075); } }
}
</style>
