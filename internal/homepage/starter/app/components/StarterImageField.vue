<script setup lang="ts">
import { computed, ref, useId, type ComponentPublicInstance } from 'vue'
import NativeImageField from '#content/app/components/admin/ContentImageField.vue'
import starter from '../../starter-homepage.json'

defineOptions({ inheritAttrs: false })

// Props
const props = defineProps<{
  modelValue?: string
  transformValue?: string
  fieldContext?: { propKey: string; arrayIndex?: number }
  propDefinition: InstanceType<typeof NativeImageField>['$props']['propDefinition']
}>()
const emit = defineEmits<{
  'update:modelValue': [value: string | undefined]
  'update:transformValue': [value: string | undefined]
}>()

// Local data
const expanded = ref(false)
const chooserId = useId()
const trigger = ref<HTMLButtonElement>()

// Computed
const isStarterField = computed(() => (props.propDefinition.ui as Record<string, unknown> | undefined)?.starterGallery === true)
const photos = computed(() => isStarterField.value && 'images' in starter ? starter.images as string[] : [])

// Local page API
/** NodePropsPanel debounces custom fields. OK unmounts the editor and drops
 * the timer. Flush the same draft as a text field would on blur, including
 * the entire array for a nested photo. Other hosts keep the normal v-model. */
function update(value: string | undefined, owner: ComponentPublicInstance | null, transform = false) {
  if (transform) emit('update:transformValue', value)
  else emit('update:modelValue', value)

  const context = props.fieldContext
  if (!isStarterField.value || !context) return
  const list = context.arrayIndex !== undefined
  const key = context.propKey + (!list && transform ? 'ImagekitTransforms' : '')
  for (let parent = owner; parent; parent = parent.$parent) {
    const { propDraft, flushPropUpdate } = parent.$props as {
      propDraft?: Record<string, unknown>
      flushPropUpdate?: (key: string, value: unknown, type: string) => void
    }
    if (!propDraft || typeof flushPropUpdate !== 'function') continue
    if (Object.hasOwn(propDraft, key)) flushPropUpdate(key, propDraft[key], list ? 'jsonarray' : 'text')
    return
  }
}

/** Clear a previous hosted crop when the editor picks a new local original. */
function choose(src: string, owner: ComponentPublicInstance | null) {
  if (props.transformValue) update(undefined, owner, true)
  update(src, owner)
  expanded.value = false
  trigger.value?.focus()
}
</script>

<template>
  <div class="starter-image-field">
    <div v-if="photos.length" class="starter-library" @keydown.esc.stop="expanded = false; trigger?.focus()">
      <button ref="trigger" class="open" type="button" data-image-field-open-library="true"
        :aria-expanded="expanded" :aria-controls="chooserId" @click="expanded = !expanded">
        {{ expanded ? 'Hide starter photos' : 'Choose a starter photo' }}
      </button>
      <div v-if="expanded" :id="chooserId" class="photos" role="group" aria-label="Starter photos">
        <button v-for="src in photos" :key="src" type="button" :aria-pressed="modelValue === src" @click="choose(src, $parent)">
          <img :src="src" :alt="src.split('/').pop()" loading="lazy">
        </button>
      </div>
    </div>
    <NativeImageField v-bind="$attrs" :field-context="fieldContext" :model-value="modelValue"
      :transform-value="transformValue" :prop-definition="propDefinition"
      @update:model-value="update($event, $parent)" @update:transform-value="update($event, $parent, true)" />
  </div>
</template>

<style scoped>
.starter-image-field { min-width: 0; width: 100%; }
.starter-library { display: grid; gap: .75rem; margin-bottom: .65rem; }
.starter-library button { padding: .2rem; background: white; border: 1px solid #adb9c8; border-radius: .4rem; cursor: pointer; }
.starter-library .open { padding: .55rem .85rem; justify-self: start; color: #173c83; font-size: .9rem; }
.photos { display: grid; grid-template-columns: repeat(auto-fit, minmax(min(6.5rem, 100%), 1fr)); gap: .55rem; }
.photos button:is(:hover, [aria-pressed="true"]) { border-color: #2052bd; box-shadow: 0 0 0 1px #2052bd; }
.photos img { width: 100%; aspect-ratio: 1.15; object-fit: cover; border-radius: .25rem; }
</style>
