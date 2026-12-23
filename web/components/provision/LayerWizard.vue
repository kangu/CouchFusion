<script setup lang="ts">
import { reactive, ref } from 'vue'
import { branchError, projectNameError } from '../../utils/configuration'
import ProvisionDialog from './ProvisionDialog.vue'

export interface LayerFormValue { name: string; branch: string }
const props = defineProps<{ open: boolean; busy?: boolean; expired?: boolean; error?: string; defaultBranch?: string | undefined }>()
const emit = defineEmits<{ close: []; submit: [value: LayerFormValue] }>()
const review = ref(false)
const form = reactive<LayerFormValue>({ name: '', branch: props.defaultBranch || 'main' })

function submit() {
  if (props.expired || props.busy || branchError(form.branch) || projectNameError(form.name)) return
  if (!review.value) review.value = true
  else emit('submit', { ...form })
}
</script>

<template>
  <ProvisionDialog v-if="open" title="Create a layer" :busy="busy" :error="error" @close="emit('close')">
    <p class="eyebrow">Shared Nuxt layer</p>
    <h2>{{ expired ? 'Layer draft' : review ? 'Review layer' : 'Create a layer' }}</h2>
    <dl v-if="expired" class="review-list">
      <div><dt>Name</dt><dd>{{ form.name }}</dd></div>
      <div><dt>Branch</dt><dd>{{ form.branch }}</dd></div>
    </dl>
    <form v-else @submit.prevent="submit">
      <template v-if="!review">
        <label>Layer name<input v-model="form.name" required autocapitalize="off"
          :aria-invalid="Boolean(form.name && projectNameError(form.name))" aria-describedby="layer-name-error"></label>
        <small v-show="form.name && projectNameError(form.name)" id="layer-name-error" class="field-error">{{ projectNameError(form.name) }}</small>
        <label>Starter branch<input v-model="form.branch" name="branch"></label>
        <small v-if="branchError(form.branch)" class="field-error">{{ branchError(form.branch) }}</small>
      </template>
      <dl v-else class="review-list">
        <div><dt>Name</dt><dd>{{ form.name }}</dd></div>
        <div><dt>Branch</dt><dd>{{ form.branch }}</dd></div>
      </dl>
      <div class="button-row">
        <button v-if="review" class="action-button" type="button" @click="review = false">Back</button>
        <button class="action-button action-button--primary" type="submit" :disabled="busy || Boolean(branchError(form.branch) || projectNameError(form.name))">
          {{ review ? 'Create layer' : 'Review' }}
        </button>
      </div>
    </form>
  </ProvisionDialog>
</template>
