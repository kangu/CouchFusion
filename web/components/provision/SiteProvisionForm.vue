<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { branchError, projectNameError, runtimeLabels } from '../../utils/configuration'
import type { SiteRuntime } from '../../types/api'

export interface SiteFormValue {
  name: string
  runtime: SiteRuntime
  modules: string[]
  dbLoginPrefix: string
  branch: string
  username?: string
  password?: string
}

const props = withDefaults(defineProps<{ modules?: string[]; requiredModules?: string[]; busy?: boolean; expired?: boolean; defaultModules?: string[]; defaultBranch?: string | undefined; defaultRuntime?: SiteRuntime | undefined }>(), {
  modules: () => [],
  defaultModules: () => [],
  requiredModules: () => [],
})
const emit = defineEmits<{ submit: [value: SiteFormValue] }>()
const step = ref(1)
const form = reactive<SiteFormValue>({
  name: '', runtime: props.defaultRuntime ?? 'bun', dbLoginPrefix: '', branch: props.defaultBranch || 'main',
  modules: [...new Set([...props.requiredModules, ...props.defaultModules.filter(item => props.modules.includes(item))])],
})
const stepOneValid = computed(() => !projectNameError(form.name) && /^[a-z]{2}$/.test(form.dbLoginPrefix) && !branchError(form.branch))
const optionalModules = computed(() => props.modules.filter(module => !props.requiredModules.includes(module)))
const auth = computed(() => form.modules.includes('auth'))
const siteLogin = ref(false)
const username = ref('')
const password = ref('')
const loginValid = computed(() => !siteLogin.value || (Boolean(username.value.trim()) && !/[:\r\n]/.test(username.value) && Boolean(password.value.trim())))

function clearLogin() {
  username.value = ''
  password.value = ''
}
watch(auth, enabled => { if (!enabled) siteLogin.value = false })
watch(siteLogin, enabled => { if (!enabled) clearLogin() })
watch(() => props.expired, expired => {
  if (expired) {
    siteLogin.value = false
    clearLogin()
  }
})

function toggleModule(module: string) {
  form.modules = form.modules.includes(module)
    ? form.modules.filter(item => item !== module)
    : [...form.modules, module]
}

function advanceOrSubmit() {
  if (props.busy || props.expired) return
  if (step.value === 1) {
    if (!stepOneValid.value) return
    step.value++
    return
  }
  if (step.value < 3) {
    if (!loginValid.value) return
    step.value++
    return
  }
  if (!loginValid.value) return
  const payload = { ...form, modules: [...new Set([...props.requiredModules, ...form.modules])] }
  if (auth.value && siteLogin.value) {
    payload.username = username.value.trim()
    payload.password = password.value
    clearLogin()
    step.value = 2
  }
  emit('submit', payload)
}
</script>

<template>
  <p v-if="!expired" class="eyebrow">Site provisioning · {{ step }}/3</p>
  <h2>{{ expired ? 'Site draft' : step === 3 ? 'Review site' : 'Create a site' }}</h2>
  <dl v-if="expired" class="review-list">
    <div><dt>Runtime</dt><dd>{{ runtimeLabels[form.runtime] }}</dd></div>
    <div><dt>Site</dt><dd>{{ form.name }}</dd></div><div><dt>Database prefix</dt><dd>{{ form.dbLoginPrefix }}</dd></div>
    <div><dt>Branch</dt><dd>{{ form.branch }}</dd></div><div><dt>Modules</dt><dd>{{ form.modules.join(', ') || 'None' }}</dd></div>
  </dl>
  <form v-else autocomplete="off" @submit.prevent="advanceOrSubmit">
    <template v-if="step === 1">
      <label>Site name<input v-model="form.name" name="name" required autocapitalize="off" placeholder="storefront"
        :aria-invalid="Boolean(form.name && projectNameError(form.name))" aria-describedby="site-name-error"></label>
      <small v-show="form.name && projectNameError(form.name)" id="site-name-error" class="field-error">{{ projectNameError(form.name) }}</small>
      <label>Database login prefix<input v-model="form.dbLoginPrefix" name="dbLoginPrefix" pattern="[a-z]{2}" minlength="2" maxlength="2" required placeholder="ac" aria-describedby="db-login-prefix-help"></label>
      <p id="db-login-prefix-help" class="dialog__note">Exactly two lowercase letters. CouchFusion stores this as {{ form.dbLoginPrefix || '••' }}-.</p>
      <label>Site runtime
        <select v-model="form.runtime" name="runtime">
          <option v-for="(label, value) in runtimeLabels" :key="value" :value="value">{{ label }}</option>
        </select>
      </label>
      <label>Starter branch<input v-model="form.branch" name="branch"></label>
      <small v-if="branchError(form.branch)" class="field-error">{{ branchError(form.branch) }}</small>
    </template>
    <template v-else-if="step === 2">
      <fieldset :disabled="busy">
        <legend>{{ requiredModules.length ? 'Modules' : 'Optional modules' }}</legend>
        <label v-for="item in requiredModules" :key="item" class="check-row"><input type="checkbox" checked disabled> {{ item }} (required)</label>
        <label v-for="item in optionalModules" :key="item" class="check-row"><input type="checkbox" :checked="form.modules.includes(item)" @change="toggleModule(item)"> {{ item }}</label>
      </fieldset>
      <fieldset v-if="auth" :disabled="busy" class="site-login">
        <legend>Local CouchDB</legend>
        <p class="dialog__note">Auth uses the stored admin login by default. CouchFusion saves the login and cookie secret in this site’s private <code>.env</code> file.</p>
        <label class="check-row"><input v-model="siteLogin" data-test="site-login" type="checkbox">Enter credentials for this site</label>
        <template v-if="siteLogin">
          <label>Admin username<input v-model="username" autocomplete="username" autocapitalize="off" spellcheck="false" required></label>
          <small v-if="username.includes(':')" class="field-error">Enter the admin username without a colon.</small>
          <label>Admin password<input v-model="password" type="password" autocomplete="off" required></label>
          <p class="dialog__note">These credentials apply to this request only. They won’t replace the stored admin login.</p>
        </template>
      </fieldset>
    </template>
    <dl v-else class="review-list">
      <div><dt>Runtime</dt><dd>{{ runtimeLabels[form.runtime] }}</dd></div>
      <div><dt>Site</dt><dd>{{ form.name }}</dd></div><div><dt>Database prefix</dt><dd>{{ form.dbLoginPrefix }}-</dd></div><div><dt>Branch</dt><dd>{{ form.branch }}</dd></div><div><dt>Modules</dt><dd>{{ [...new Set([...requiredModules, ...form.modules])].join(', ') || 'None' }}</dd></div>
      <div v-if="auth"><dt>CouchDB</dt><dd>{{ siteLogin ? 'Site login' : 'Stored login' }}</dd></div>
    </dl>
    <div class="button-row">
      <button v-if="step > 1" class="action-button" type="button" :disabled="busy" @click="step--">Back</button>
      <button class="action-button action-button--primary" type="submit" :disabled="busy || (step === 1 ? !stepOneValid : !loginValid)">{{ step === 3 ? 'Create site' : 'Continue' }}</button>
    </div>
  </form>
</template>

<style scoped>
.site-login { min-width: 0; gap: .75rem; }
.site-login .dialog__note { font: 400 .9rem/1.5 var(--body, sans-serif); letter-spacing: normal; text-transform: none; }
</style>
