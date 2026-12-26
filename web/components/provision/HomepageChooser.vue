<script setup lang="ts">
import { computed, nextTick, ref, useId } from 'vue'
import { ApiClientError } from '../../composables/useApi'
import type { HomepageOption, Site } from '../../types/api'

const props = defineProps<{ sitePath: string; choices: HomepageOption[]; busy?: boolean }>()
const emit = defineEmits<{ configured: [site: Site] }>()
const api = useApi()
const group = useId()
const choice = ref('')
const selected = computed(() => props.choices.find(option => option.id === choice.value))
const preview = ref<HomepageOption>()
const dialog = ref<HTMLDialogElement>()
const confirm = ref<HTMLButtonElement>()
const previewFailed = ref(false)
const saving = ref(false)
const error = ref('')
const locked = computed(() => saving.value || props.busy)

async function show(option: HomepageOption) {
  preview.value = option
  previewFailed.value = false
  await nextTick()
  dialog.value?.showModal()
}

async function usePreview(option: HomepageOption) {
  choice.value = option.id
  dialog.value?.close()
  await nextTick()
  confirm.value?.focus()
}

async function submit() {
  if (!selected.value || locked.value) return
  const path = props.sitePath
  saving.value = true
  error.value = ''
  try {
    const site = await api.post<Site>(path + '/homepage', { template: selected.value.id })
    if (path === props.sitePath) emit('configured', site)
  } catch (cause) {
    // A previous response may have been lost, or another tab finished setup.
    if (cause instanceof ApiClientError && cause.code === 'conflict') {
      const current = await api.get<Site>(path).catch(() => undefined)
      if (current?.homepage && current.homepage.template !== 'pending' && path === props.sitePath) {
        emit('configured', current)
        return
      }
    }
    error.value = cause instanceof Error ? cause.message : 'Could not save your homepage choice. Try again.'
  } finally {
    saving.value = false
  }
}
</script>

<template>
  <form class="homepage-chooser" :aria-busy="saving" @submit.prevent="submit">
    <fieldset :disabled="locked">
      <legend class="sr-only">Choose your starting point</legend>
      <div class="choices">
        <div v-for="option in choices" :key="option.id" class="choice" :class="{ chosen: choice === option.id }">
          <label>
            <span v-if="option.id === 'empty'" class="empty artwork">
              <svg width="48" height="56" viewBox="0 0 48 56" fill="none" aria-hidden="true">
                <path d="M5 2h25l13 13v39H5z" fill="#fffdf8" stroke="currentColor" stroke-width="1.5" />
                <path d="M30 2v13h13M16 31h16m-8-8v16" stroke="currentColor" stroke-width="1.5" />
              </svg>
            </span>
            <img v-else class="artwork" :src="`/art/homepages/${option.id}.webp`" alt="">
            <span class="choice-name">
              <input v-model="choice" type="radio" :name="group" :value="option.id" :aria-label="option.name"
                :aria-describedby="`${group}-${option.id}`" required @change="error = ''">
              {{ option.name }}
            </span>
            <span class="summary" :id="`${group}-${option.id}`">{{ option.description }}</span>
          </label>
          <button v-if="option.id !== 'empty'" type="button" class="preview" :aria-label="`Preview ${option.name}`"
            aria-haspopup="dialog" @click="show(option)">Preview <span aria-hidden="true">↗</span></button>
        </div>
      </div>
    </fieldset>
    <p class="explanation" aria-live="polite">
      <template v-if="choice === 'empty'">No page will be created. You can add a homepage in Content Builder when you’re ready.</template>
      <template v-else>On first start, a template publishes Home at / in an unused database. Existing content stays untouched. Edit the text and images in Builder and remove the prompt guide before launch.</template>
    </p>
    <p v-if="error" class="notice notice--error" role="alert">{{ error }}</p>
    <button ref="confirm" class="compact-button compact-button--primary confirm" type="submit" :disabled="locked || !selected">
      {{ saving ? 'Saving…' : choice === 'empty' ? 'Start empty' : selected ? 'Use ' + selected.name : 'Choose a starting point' }}
    </button>
    <dialog ref="dialog" :aria-label="preview?.name + ' homepage preview'" @close="preview = undefined">
      <template v-if="preview">
        <header>
          <strong>{{ preview.name }}</strong>
          <button type="button" class="compact-button compact-button--primary" :disabled="locked" @click="usePreview(preview)">Select template</button>
          <button type="button" class="compact-button" autofocus @click="dialog?.close()">Close</button>
        </header>
        <div class="page-preview" tabindex="0" role="region" :aria-label="preview.description">
          <p v-if="previewFailed" class="notice notice--error" role="alert">This preview could not load. Close it and try again.</p>
          <picture v-else>
            <source media="(max-width: 39rem)" :srcset="`/art/homepages/${preview.id}-phone.webp`">
            <img :src="`/art/homepages/${preview.id}-page.webp`" :alt="preview.name + ' full homepage'" @error="previewFailed = true">
          </picture>
        </div>
      </template>
    </dialog>
  </form>
</template>

<style scoped>
.homepage-chooser {
  display: grid;
  grid-template-columns: minmax(0, 1fr);
  container-type: inline-size;
  gap: 1.15rem;
  color: var(--ink);
  font: 480 1rem/1.45 var(--studio-ui);
}
.homepage-chooser fieldset { min-width: 0; border: 0; margin: 0; padding: 0; }
.choices { display: grid; grid-template-columns: repeat(2, minmax(0, 1fr)); gap: .85rem; }
.choice { display: flex; flex-direction: column; border: 1px solid #c1c6be; border-radius: .6rem; background: #fffef9; }
.choice.chosen { border-color: #0e605a; background: #edf6f1; box-shadow: inset 0 0 0 1px #0e605a; }
.choice:has(input:focus-visible) { outline: 2px solid #0e605a; outline-offset: 3px; }
.choice label { display: grid; cursor: pointer; }
.choice-name { display: flex; align-items: center; gap: .55rem; margin: .85rem .85rem 0; font-size: 1.02rem; font-weight: 670; }
.choice input { width: 1.05rem; height: 1.05rem; accent-color: #0e605a; margin: 0; flex-shrink: 0; }
.artwork { display: block; width: calc(100% - .8rem); margin: .4rem .4rem 0; border-radius: .32rem; aspect-ratio: 1.6; object-fit: cover; object-position: top; }
.empty { display: grid; place-items: center; background: #e8ebe5; color: #488078; }
.empty svg { max-height: 73%; }
.summary { margin: .35rem .85rem 1rem; color: #4b5851; line-height: 1.42; font-size: .9rem; }
.preview { align-self: flex-start; margin: auto .85rem .5rem; min-height: 2.45rem; color: #0e605a; background: none; border: 0; font: 650 .92rem/1.4 var(--studio-ui); padding: 0; cursor: pointer; }
.preview:hover { text-decoration: underline; text-underline-offset: .22em; }
.explanation { margin: 0; font-size: .95rem; line-height: 1.5; color: #43504b; }
.confirm { justify-self: start; }
dialog { width: min(94vw, 72rem); max-width: 96vw; height: 92dvh; max-height: 92dvh; padding: 0; border: 0; border-radius: .7rem; color: var(--ink); background: #f9f8f2; margin: auto; }
dialog[open] { display: flex; flex-direction: column; }
dialog::backdrop { background: #081916bc; }
dialog header { display: flex; flex-wrap: wrap; align-items: center; gap: .65rem; padding: .8rem 1rem; border-bottom: 1px solid #c1c6be; }
dialog strong { margin-right: auto; }
.page-preview { flex: 1; overflow-y: auto; overscroll-behavior: contain; }
.page-preview img { display: block; width: 100%; }
@container (min-width: 45rem) {
  .choices { grid-template-columns: repeat(4, minmax(0, 1fr)); }
}
@container (max-width: 23rem) {
  .choices { grid-template-columns: 1fr; }
  .choice { display: grid; grid-template-columns: 35% 1fr auto; align-items: center; }
  .choice label { display: contents; }
  .summary { grid-column: 1/3; margin-block: .7rem; }
  .choice:first-child .summary { grid-column: 1/-1; }
  .preview { margin: auto .75rem; grid-row: 2; grid-column: 3; }
  .choice-name { grid-column: 2/4; margin: .45rem; }
  .choice .artwork { max-height: 6rem; }
}
@media (prefers-reduced-motion: no-preference) {
  .choice { transition: border-color .2s, background-color .2s; }
  .choice:hover { border-color: #0e605a; }
}
</style>
