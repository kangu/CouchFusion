<script setup lang="ts">
import { computed, reactive, ref } from 'vue'
import { branchError, projectNameError } from '../../utils/configuration'

export interface SiteFormValue {
  name: string
  modules: string[]
  dbLoginPrefix: string
  branch: string
}

const props = withDefaults(defineProps<{ modules?: string[]; requiredModules?: string[]; busy?: boolean; defaultModules?: string[]; defaultBranch?: string | undefined }>(), {
  modules: () => [],
  defaultModules: () => [],
  requiredModules: () => [],
})
const emit = defineEmits<{ submit: [value: SiteFormValue] }>()
const step = ref(1)
const form = reactive<SiteFormValue>({
  name: '', dbLoginPrefix: '', branch: props.defaultBranch || 'main',
  modules: [...new Set([...props.requiredModules, ...props.defaultModules.filter(item => props.modules.includes(item))])],
})
const stepOneValid = computed(() => !projectNameError(form.name) && /^[a-z]{2}$/.test(form.dbLoginPrefix) && !branchError(form.branch))
const optionalModules = computed(() => props.modules.filter(module => !props.requiredModules.includes(module)))

function toggleModule(module: string) {
  form.modules = form.modules.includes(module)
    ? form.modules.filter(item => item !== module)
    : [...form.modules, module]
}

function advanceOrSubmit() {
  if (props.busy) return
  if (step.value === 1) {
    if (!stepOneValid.value) return
    step.value++
    return
  }
  if (step.value < 3) {
    step.value++
    return
  }
  emit('submit', { ...form, modules: [...new Set([...props.requiredModules, ...form.modules])] })
}
</script>

<template>
  <p class="eyebrow">Site provisioning · {{ step }}/3</p>
  <h2>{{ step === 3 ? 'Review site' : 'Create a site' }}</h2>
  <form @submit.prevent="advanceOrSubmit">
    <template v-if="step === 1">
      <label>Site name<input v-model="form.name" name="name" required autocapitalize="off" placeholder="storefront"
        :aria-invalid="Boolean(form.name && projectNameError(form.name))" aria-describedby="site-name-error"></label>
      <small v-show="form.name && projectNameError(form.name)" id="site-name-error" class="field-error">{{ projectNameError(form.name) }}</small>
      <label>Database login prefix<input v-model="form.dbLoginPrefix" name="dbLoginPrefix" pattern="[a-z]{2}" minlength="2" maxlength="2" required placeholder="ac" aria-describedby="db-login-prefix-help"></label>
      <p id="db-login-prefix-help" class="dialog__note">Exactly two lowercase letters. CouchFusion stores this as {{ form.dbLoginPrefix || '••' }}-.</p>
      <label>Starter branch<input v-model="form.branch" name="branch"></label>
      <small v-if="branchError(form.branch)" class="field-error">{{ branchError(form.branch) }}</small>
    </template>
    <fieldset v-else-if="step === 2">
      <legend>{{ requiredModules.length ? 'Modules' : 'Optional modules' }}</legend>
      <label v-for="item in requiredModules" :key="item" class="check-row"><input type="checkbox" checked disabled> {{ item }} (required)</label>
      <label v-for="item in optionalModules" :key="item" class="check-row"><input type="checkbox" :checked="form.modules.includes(item)" @change="toggleModule(item)"> {{ item }}</label>
    </fieldset>
    <dl v-else class="review-list">
      <div><dt>Site</dt><dd>{{ form.name }}</dd></div><div><dt>Database prefix</dt><dd>{{ form.dbLoginPrefix }}-</dd></div><div><dt>Branch</dt><dd>{{ form.branch }}</dd></div><div><dt>Modules</dt><dd>{{ [...new Set([...requiredModules, ...form.modules])].join(', ') || 'None' }}</dd></div>
    </dl>
    <div class="button-row"><button v-if="step > 1" class="action-button" type="button" @click="step--">Back</button><button class="action-button action-button--primary" type="submit" :disabled="busy || (step === 1 && !stepOneValid)">{{ step === 3 ? 'Create site' : 'Continue' }}</button></div>
  </form>
</template>
