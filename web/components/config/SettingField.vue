<script setup lang="ts">
import { computed } from 'vue'
import type { Setting } from '../../composables/useConfigDraft'
import { displayValue, sourceLabels } from '../../utils/configuration'

const props = defineProps<{ field: Setting; group?: boolean; label?: string; hint?: string }>()
const source = computed(() => {
  const { source, resetting, changed } = props.field
  if (resetting) return `Reset to ${source ? sourceLabels[source].toLowerCase() : 'default'}`
  if (changed) return 'Edited'
  if (source === 'workspace') return 'This workspace'
  if (source === 'global') return 'From global settings'
  return source === 'embedded' ? 'Built-in' : 'New module'
})
</script>

<template>
  <div class="setting" :class="{ 'setting--changed': field.changed }">
    <div class="setting__head">
      <component :is="group ? 'span' : 'label'" :id="field.path + '-label'" :for="group ? undefined : field.path" class="setting__label">
        {{ label || field.label }}
      </component>
      <span class="setting__source">{{ source }}</span>
      <button v-if="field.canUndo" type="button" class="settings-link" :data-undo="field.path"
        :aria-label="`Undo ${field.label}`" @click="field.undo">Undo</button>
      <button v-else-if="field.canReset" type="button" class="settings-link" :data-reset="field.path"
        :aria-label="`Reset ${field.label}`" @click="field.reset">Reset</button>
    </div>
    <slot :attributes="{
      id: field.path,
      name: field.path,
      'aria-invalid': field.error ? 'true' as const : undefined,
      'aria-describedby': field.path + '-note',
    }" />
    <div :id="field.path + '-note'" class="setting__note">
      <p v-if="field.error" class="settings-error">{{ field.error }}</p>
      <p v-else-if="hint">{{ hint }}</p>
      <p v-if="field.canReset && !field.resetting">
        {{ field.inheritedSource === 'global' ? 'Global' : 'Built-in' }} value
        <strong>{{ displayValue(field.inherited, field.path) }}</strong>
      </p>
      <p v-if="field.resetting">Saving will remove this override. Future changes to the inherited value will apply here.</p>
    </div>
  </div>
</template>
