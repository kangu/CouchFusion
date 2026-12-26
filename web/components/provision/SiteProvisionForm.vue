<script setup lang="ts">
import { computed, reactive, ref, watch } from 'vue'
import { branchError, projectNameError, runtimeLabels } from '../../utils/configuration'
import { editorChoices, supportsEditor, useEditorAccount, type EditorAccount } from '../../composables/useEditorAccount'
import EditorAccountFields from './EditorAccountFields.vue'
import type { SiteRuntime } from '../../types/api'

export interface SiteFormValue {
  name: string
  runtime: SiteRuntime
  modules: string[]
  dbLoginPrefix: string
  branch: string
  requireSplitBuilds?: boolean
  username?: string
  password?: string
  editor?: EditorAccount
}

const props = withDefaults(defineProps<{ modules?: string[]; requiredModules?: string[]; busy?: boolean; expired?: boolean; defaultModules?: string[]; defaultBranch?: string | undefined; defaultRuntime?: SiteRuntime | undefined; starterUrl?: string | undefined }>(), {
  modules: () => [],
  defaultModules: () => [],
  requiredModules: () => [],
})
const emit = defineEmits<{ submit: [value: SiteFormValue] }>()
const step = ref(1)
const heading = ref<HTMLElement>()
watch(step, () => heading.value?.focus(), { flush: 'post' })
const form = reactive<SiteFormValue>({
  name: '', runtime: props.defaultRuntime ?? 'bun', dbLoginPrefix: '', branch: props.defaultBranch || 'main',
  modules: [...new Set([...props.requiredModules, ...props.defaultModules.filter(item => props.modules.includes(item))])],
})
const stepOneValid = computed(() => !projectNameError(form.name) && /^[a-z]{2}$/.test(form.dbLoginPrefix) && !branchError(form.branch))
const optionalModules = computed(() => props.modules.filter(module => !props.requiredModules.includes(module)))
const auth = computed(() => form.modules.includes('auth'))
const editorEnabled = computed(() => supportsEditor(form.modules))
const editor = useEditorAccount()
const reviewStep = computed(() => editorEnabled.value ? 4 : 3)
const reviewing = computed(() => step.value === reviewStep.value)
const requireSplitBuilds = ref(/\/CouchFusion-StarterApp(?:\.git)?\/?$/i.test(props.starterUrl ?? ''))
const siteLogin = ref(false)
const username = ref('')
const password = ref('')
const loginValid = computed(() => !siteLogin.value || (Boolean(username.value.trim()) && !/[:\r\n]/.test(username.value) && Boolean(password.value.trim())))
const canContinue = computed(() => stepOneValid.value && (step.value < 2 || loginValid.value) &&
  (step.value < 3 || !editorEnabled.value || editor.valid))

function clearLogin() {
  username.value = ''
  password.value = ''
}
watch(auth, enabled => { if (!enabled) siteLogin.value = false })
watch(siteLogin, enabled => { if (!enabled) clearLogin() })
watch([editorEnabled, () => form.dbLoginPrefix, () => form.name], () => {
  editor.clear()
  editor.fields.mode = 'create'
})
watch(() => props.expired, expired => {
  if (expired) {
    siteLogin.value = false
    clearLogin()
    editor.clear()
  }
})

function toggleModule(module: string) {
  form.modules = form.modules.includes(module)
    ? form.modules.filter(item => item !== module)
    : [...form.modules, module]
}

function advanceOrSubmit() {
  if (props.busy || props.expired || !canContinue.value) return
  if (!reviewing.value) {
    step.value++
    return
  }
  const payload = { ...form, modules: [...new Set([...props.requiredModules, ...form.modules])] }
  if (requireSplitBuilds.value) payload.requireSplitBuilds = true
  const account = editorEnabled.value && editor.take()
  if (account) {
    payload.editor = account
    step.value = 3
  }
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
  <p v-if="!expired" class="eyebrow">Site provisioning · {{ step }}/{{ reviewStep }}</p>
  <h2 ref="heading" tabindex="-1">{{ expired ? 'Site draft' : reviewing ? 'Review site' : step === 3 ? 'Set up your editor account' : 'Create a site' }}</h2>
  <dl v-if="expired" class="review-list">
    <div><dt>Runtime</dt><dd>{{ runtimeLabels[form.runtime] }}</dd></div>
    <div><dt>Site</dt><dd>{{ form.name }}</dd></div><div><dt>Database prefix</dt><dd>{{ form.dbLoginPrefix }}</dd></div>
    <div><dt>Branch</dt><dd>{{ form.branch }}</dd></div><div><dt>Modules</dt><dd>{{ form.modules.join(', ') || 'None' }}</dd></div>
    <div><dt>Production builds</dt><dd>{{ requireSplitBuilds ? 'Public and private admin required' : 'Use available starter builds' }}</dd></div>
  </dl>
  <form v-else autocomplete="off" @submit.prevent="advanceOrSubmit">
    <template v-if="step === 1">
      <label>Site name<input v-model="form.name" name="name" required autocapitalize="off" placeholder="storefront"
        :aria-invalid="Boolean(form.name && projectNameError(form.name))" aria-describedby="site-name-error"></label>
      <small v-show="form.name && projectNameError(form.name)" id="site-name-error" class="field-error">{{ projectNameError(form.name) }}</small>
      <label>Database login prefix<input v-model="form.dbLoginPrefix" name="dbLoginPrefix" pattern="[a-z]{2}" minlength="2" maxlength="2" required placeholder="ac" aria-describedby="db-login-prefix-help"></label>
      <p id="db-login-prefix-help" class="dialog__note">Choose two lowercase letters. Sites with the same prefix share content and accounts on this CouchDB server.</p>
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
        <p class="dialog__note">The site uses the stored CouchDB admin login to connect to the database. CouchFusion saves it and the cookie secret in the site’s private <code>.env</code> file.</p>
        <p v-if="editorEnabled" class="dialog__note">You’ll choose a separate Content Builder sign-in next.</p>
        <p v-if="form.modules.includes('content')" class="dialog__note">After installation, choose an empty site or one of three editable homepages.</p>
        <label class="check-row"><input v-model="siteLogin" data-test="site-login" type="checkbox">Enter credentials for this site</label>
        <template v-if="siteLogin">
          <label>Admin username<input v-model="username" autocomplete="username" autocapitalize="off" spellcheck="false" required></label>
          <small v-if="username.includes(':')" class="field-error">Enter the admin username without a colon.</small>
          <label>Admin password<input v-model="password" type="password" autocomplete="off" required></label>
          <p class="dialog__note">These credentials apply to this request only. They won’t replace the stored admin login.</p>
        </template>
      </fieldset>
    </template>
    <EditorAccountFields v-else-if="!reviewing" :account="editor" :busy="busy" allow-later />
    <dl v-else class="review-list">
      <div><dt>Runtime</dt><dd>{{ runtimeLabels[form.runtime] }}</dd></div>
      <div><dt>Site</dt><dd>{{ form.name }}</dd></div><div><dt>Database prefix</dt><dd>{{ form.dbLoginPrefix }}-</dd></div><div><dt>Branch</dt><dd>{{ form.branch }}</dd></div><div><dt>Modules</dt><dd>{{ [...new Set([...requiredModules, ...form.modules])].join(', ') || 'None' }}</dd></div>
      <div v-if="auth"><dt>CouchDB</dt><dd>{{ siteLogin ? 'Site login' : 'Stored login' }}</dd></div>
      <div v-if="editorEnabled"><dt>Editor account</dt><dd>{{ editorChoices[editor.fields.mode] }}</dd></div>
      <div v-if="editorEnabled && editor.fields.mode !== 'later'"><dt>Sign in as</dt><dd>{{ editor.fields.username.trim() }}</dd></div>
    </dl>
    <fieldset v-if="reviewing" class="site-builds" :disabled="busy">
      <legend>Production builds</legend>
      <p><strong>Public</strong> serves visitor pages and approved APIs on your public URL.</p>
      <p><strong>Private admin</strong> keeps sign-in, editing and management APIs on a separate, restricted URL.</p>
      <label class="check-row"><input v-model="requireSplitBuilds" type="checkbox" name="requireSplitBuilds" aria-describedby="site-builds-help">Require both builds</label>
      <small id="site-builds-help">The standard starter includes both. Select this to stop setup if a custom starter lacks support.</small>
    </fieldset>
    <div class="button-row site-actions">
      <button v-if="step > 1" class="compact-button" type="button" :disabled="busy" @click="step--">Back</button>
      <button class="compact-button compact-button--primary" type="submit" :disabled="busy || !canContinue">{{ reviewing ? 'Create site' : 'Continue' }}</button>
    </div>
  </form>
</template>

<style scoped>
.site-login { min-width: 0; gap: .75rem; }
.site-actions { justify-content: flex-end; flex-wrap: wrap; }
.site-actions button { min-width: min(7rem, 100%); }
.site-login .dialog__note { font: 400 .9rem/1.5 var(--body, sans-serif); letter-spacing: normal; text-transform: none; }
.site-builds { min-width: 0; margin: 0; padding: .8rem 1rem; border: 1px solid var(--line-paper); }
.site-builds :is(legend, p, label.check-row, small) {
  margin: 0; font: 400 .94rem/1.45 var(--body); text-transform: none; letter-spacing: normal;
}
.site-builds :is(legend, label.check-row, strong) { font-weight: 650; color: var(--ink); }
.site-builds label.check-row { padding: .35rem 0 0; cursor: pointer; }
.site-builds .check-row input[type="checkbox"] { margin: 0; width: 1.1rem; height: 1.1rem; flex: none; accent-color: #0e605a; }
.site-builds small { font-size: .85rem; color: #475651; }
</style>
