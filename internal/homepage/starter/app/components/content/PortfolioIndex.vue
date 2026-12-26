<script lang="ts">
export const builderComponentMeta = { category: 'hero', description: 'A typographic opening and an illustrated, keyboard-accessible index of projects.' }
export const builderFieldMeta = {
  heading: { localized: true }, text: { localized: true }, navigationLabel: { localized: true },
  'projects.image': { description: 'Local image path or ImageKit URL', ui: { component: 'ContentImageField', starterGallery: true, folder: 'content-editor' } },
  'projects.imageAlt': { localized: true }, 'projects.label': { localized: true },
  actionLabel: { localized: true, ui: { focusGroup: 'action' } },
  actionHref: { ui: { focusGroup: 'action' } },
}
</script>

<script setup lang="ts">
import { useLanding } from '../../composables/useLanding'

type TextAreaString = string

// Props
withDefaults(defineProps<{
  heading?: string
  navigationLabel?: string
  text?: TextAreaString
  actionLabel?: string
  actionHref?: string
  projects?: { label: string; href: string; image: string; imageAlt: string }[]
}>(), {
  heading: 'Selected work', navigationLabel: 'Projects', text: '', actionLabel: '', actionHref: '',
  projects: () => [{ label: 'Project', href: '#project', image: '', imageAlt: '' }],
})

// Composables
const { field, picture, destination } = useLanding()
</script>

<template>
  <section id="top" class="landing-block portfolio" data-palette="ink">
    <div class="lp-frame">
      <div class="heading">
        <h1 class="lp-title" :data-prop-id="field('heading')">{{ heading }}</h1>
        <div class="intro">
          <p v-if="text" :data-prop-id="field('text')">{{ text }}</p>
          <a v-if="actionLabel && destination(actionHref)" :href="destination(actionHref)" class="lp-link" :data-prop-id="field('actionHref')">
            <span :data-prop-id="field('actionLabel')">{{ actionLabel }}</span>
          </a>
        </div>
      </div>
      <nav class="plates" :aria-label="navigationLabel">
        <a v-for="(project, i) in projects" :key="i" :href="destination(project.href)" :data-prop-id="field(`projects.${i}.href`)">
          <!-- For a nested image the inline editor prefers its nearest marked parent. -->
          <figure v-if="project.image" :style="{ '--plate': i }" :data-prop-id="field(`projects.${i}.image`)">
            <img :src="picture(project.image, 'image', project)" :alt="project.imageAlt" :data-prop-id="field(`projects.${i}.imageAlt`)">
          </figure>
          <span :data-prop-id="field(`projects.${i}.label`)">{{ project.label }}</span>
        </a>
      </nav>
    </div>
  </section>
</template>

<style scoped>
.portfolio .lp-frame { padding-block: clamp(2rem, 4.2cqi, 5rem) 2rem; }
.heading { display: grid; grid-template-columns: minmax(0, 1fr) 21%; align-items: end; gap: 2rem; }
.portfolio .lp-title { font-size: min(12.2cqi, 13rem); line-height: .91; letter-spacing: -.033em; word-spacing: .04em; }
.intro { font-size: clamp(1.1rem, 1.52cqi, 1.55rem); line-height: 1.15; letter-spacing: -.035em; text-wrap: pretty; }
.intro .lp-link { margin-top: .5rem; }
.plates { display: flex; gap: clamp(.5rem, 1.05cqi, 1.25rem); margin-top: clamp(2rem, 4cqi, 5rem); }
.plates a { flex: 1 1 0; min-width: 0; }
.plates a:first-child { flex-grow: 1.8; }
figure { overflow: hidden; background: #e6e5e2; }
.plates img { height: clamp(20rem, 36cqi, 42rem); }
.plates a > span { display: block; padding-block: .8rem; font-size: clamp(1.1rem, 1.8cqi, 1.65rem); line-height: 1.1; letter-spacing: -.045em; }
.plates a:is(:hover, :focus-visible) span { text-decoration: underline; text-underline-offset: .2em; }
@container (min-width: 49rem) {
  .plates:has(:is(a:hover, a:focus-visible)) a { flex-grow: 1; }
  .plates:has(a) a:is(:hover, :focus-visible) { flex-grow: 2.2; }
}
@container (max-width: 49rem) {
  .heading { display: block; }
  .portfolio .lp-title { font-size: 15cqi; }
  .intro { display: flex; align-items: baseline; justify-content: space-between; gap: 1rem; margin-top: 1rem; font-size: 1.15rem; }
  .intro .lp-link { margin-top: 0; font-size: 1rem; }
  .intro p { max-width: 28ch; }
  .plates { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .75rem; }
  .plates a:first-child { grid-column: 1/-1; }
  .plates img { height: 43cqi; }
  .plates a:first-child img { height: 57cqi; }
  .plates a > span { padding-block: .55rem; }
}
@container (max-width: 30rem) {
  .intro { display: block; }
  .intro p { max-width: 30ch; }
  .plates { margin-top: 1rem; }
}
@media (prefers-reduced-motion: no-preference) {
  .plates a { transition: flex-grow .48s cubic-bezier(.16,.74,.24,1); }
  .plates figure { animation: lp-reveal .68s cubic-bezier(.17,.8,.2,1) calc(min(var(--plate), 4) * .075s) backwards; }
  .portfolio .lp-title { animation: set-type .68s cubic-bezier(.2,.8,.3,1) backwards; }
  @keyframes set-type { from { font-stretch: 65%; } to { font-stretch: 79%; } }
}
</style>
