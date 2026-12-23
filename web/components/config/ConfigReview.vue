<script setup lang="ts">
import type { Setting } from '../../composables/useConfigDraft'
import type { WorkspaceConfigEdit } from '../../types/api'
import { displayValue, sourceLabels, previewYAML, starterLabels } from '../../utils/configuration'

defineProps<{ changes: Setting[]; edit: WorkspaceConfigEdit; global: boolean; blockedStarters: string[] }>()

function name(field: Setting) {
  const section = field.section
  return section === 'init' || section === 'new' || section === 'create_layer'
    ? `${starterLabels[section]} · ${field.label}`
    : field.label
}
</script>

<template>
  <div class="settings-review">
    <p v-if="blockedStarters.length" class="settings-warning">
      {{ blockedStarters.join(', ') }} requires terminal credentials. Web creation will stop before cloning.
    </p>
    <dl class="change-list">
      <div v-for="field in changes" :key="field.path">
        <dt>{{ name(field) }}</dt>
        <dd>
          <span>
            <small>Before{{ field.previousSource ? ` · ${sourceLabels[field.previousSource]}` : '' }}</small>
            {{ displayValue(field.original, field.path) }}
          </span>
          <span>
            <small>{{ field.resetting ? 'After reset' : 'After save' }}{{ field.source ? ` · ${sourceLabels[field.source]}` : '' }}</small>
            <strong v-if="field.resetting && field.inherited === undefined">Remove module</strong>
            <strong v-else>{{ displayValue(field.value, field.path) }}</strong>
          </span>
        </dd>
      </div>
    </dl>
    <p v-if="global && changes.some(field => field.resetting && field.inherited === undefined)" class="settings-warning">
      Check workspace defaults before removing a global module. A workspace that still selects it may need an updated module list.
    </p>
    <details class="settings-preview">
      <summary>Preview YAML changes</summary>
      <p>Only edited settings are shown. Comments mark keys to remove. Other settings stay in the file.</p>
      <pre tabindex="0">{{ previewYAML(edit) }}</pre>
    </details>
  </div>
</template>
