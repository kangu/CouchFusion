<script setup lang="ts">
import { computed, ref, watch } from 'vue'
import type { EffectiveConfig, WorkspaceConfigEdit } from '../../types/api'

const props = defineProps<{ effective: EffectiveConfig; saving?: boolean; stale?: boolean }>()
const emit = defineEmits<{ save: [value: WorkspaceConfigEdit] }>()
const defaultRoot = ref(props.effective.config.workspace.defaultRoot)
const reviewing = ref(false)
const valid = computed(() => defaultRoot.value.startsWith('/'))
const disabled = computed(() => props.saving || props.stale)

watch(() => props.effective, (effective) => {
  defaultRoot.value = effective.config.workspace.defaultRoot
  reviewing.value = false
})

function submit() {
  if (!valid.value || disabled.value) return
  if (!reviewing.value) {
    reviewing.value = true
    return
  }
  const edit: WorkspaceConfigEdit = { workspace: { defaultRoot: defaultRoot.value } }
  if (props.effective.revision) edit.revision = props.effective.revision
  emit('save', edit)
}
</script>

<template>
  <form class="config-editor" @submit.prevent="submit">
    <template v-if="!reviewing">
      <label>Default project root <span class="source-badge">{{ effective.sources['workspace.defaultRoot'] || 'embedded' }}</span><input name="defaultRoot" v-model="defaultRoot" :disabled="disabled"></label>
      <p v-if="!valid" class="field-error">Use an absolute path.</p>
      <button class="action-button action-button--primary" type="submit" :disabled="disabled || !valid">Review changes</button>
    </template>
    <section v-else class="review-panel">
      <p class="eyebrow">Review configuration</p>
      <h2>One workspace override</h2>
      <dl class="review-list">
        <div><dt>Previous root</dt><dd>{{ effective.config.workspace.defaultRoot }}</dd></div>
        <div><dt>New root</dt><dd>{{ defaultRoot }}</dd></div>
        <div><dt>Save to</dt><dd>Workspace <code>couchfusion.yaml</code></dd></div>
      </dl>
      <div class="button-row">
        <button class="action-button" type="button" :disabled="disabled" @click="reviewing = false">Back</button>
        <button data-test="confirm-config" class="action-button action-button--primary" type="button" :disabled="disabled" @click="submit">Save override</button>
      </div>
    </section>
  </form>
</template>
