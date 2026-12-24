<script setup lang="ts">
import { computed, nextTick, ref, watch } from 'vue'
import { useConfigDraft } from '../../composables/useConfigDraft'
import { displayValue, moduleNameError, runtimeLabels, starterLabels, toolLabels, type Section } from '../../utils/configuration'
import type { AgentReadiness, CodingProvider, EffectiveConfig, WorkspaceConfigEdit } from '../../types/api'
import ConfigReview from './ConfigReview.vue'
import SettingField from './SettingField.vue'

const props = defineProps<{
  effective: EffectiveConfig
  saving?: boolean
  stale?: boolean
  setupMode?: boolean
  check?: (provider: CodingProvider) => Promise<AgentReadiness>
}>()
const emit = defineEmits<{ save: [value: WorkspaceConfigEdit]; dirty: [value: boolean]; continue: [] }>()
const { model, edit, discard, addModule, removeModule, restoreModule } = useConfigDraft(() => props.effective)
const global = computed(() => props.effective.scope === 'global')
const section = ref<Section>('general')
const moduleName = ref('')
const expanded = ref('')
const reviewing = ref(false)
const discarding = ref(false)
const heading = ref<HTMLElement>()
const reviewButton = ref<HTMLButtonElement>()
const discardButton = ref<HTMLButtonElement>()
const checking = ref(false)
const connection = ref<AgentReadiness>()
let probe = 0
const needsCheck = computed(() => model.value.tool?.changed && model.value.tool.value !== 'off' && !connection.value?.available)
const disabled = computed(() => props.saving || props.stale)
const count = computed(() => model.value.changes.length)
const dirty = computed(() => Boolean(count.value || moduleName.value))
const moduleError = computed(() => moduleNameError(moduleName.value, model.value.modules.map(item => item.name)))
const canReview = computed(() => !disabled.value && !needsCheck.value && !checking.value && count.value > 0 && !model.value.errors.length && !moduleName.value)
const selectedStarter = computed(() => model.value.starters.find(item => item.key === section.value))
const blockedStarters = computed(() => model.value.starters
  .filter(item => item.auth.value && item.protocol.value === 'https')
  .map(item => starterLabels[item.key]))
const sections = computed<{ key: Section; label: string }[]>(() => [
  { key: 'general', label: 'General' },
  ...model.value.starters.map(({ key }) => ({ key, label: starterLabels[key] })),
  { key: 'modules', label: 'Module catalog' },
  { key: 'defaults', label: 'Default modules' },
])
const title = computed(() => reviewing.value ? 'Review configuration' : sections.value.find(item => item.key === section.value)?.label)
const target = computed(() => props.effective.target || (global.value ? '~/.couchfusion/config.yaml' : 'couchfusion.yaml'))

watch(dirty, value => emit('dirty', value))
watch([() => model.value.tool?.value, () => props.effective], () => {
  probe++
  checking.value = false
  connection.value = undefined
})
watch(() => props.effective, () => {
  reviewing.value = false
  discarding.value = false
  moduleName.value = ''
})

async function checkConnection() {
  const provider = model.value.tool?.value
  if (!props.check || !provider || provider === 'off' || checking.value || disabled.value) return
  const current = ++probe
  checking.value = true
  connection.value = undefined
  try {
    const result = await props.check(provider)
    if (current === probe && result.provider === provider) connection.value = result
  } catch {
    if (current === probe) connection.value = { provider, available: false, status: 'launch_failed', problem: 'Connection check failed. Verify the local server and try again.' }
  } finally {
    if (current === probe) checking.value = false
  }
}

function changesIn(key: Section) {
  return model.value.changes.filter(change => change.section === key).length
}

function select(key: Section) {
  section.value = key
  discarding.value = false
  nextTick(() => heading.value?.focus())
}

function add() {
  if (moduleError.value || disabled.value) return
  const name = moduleName.value
  addModule(name)
  expanded.value = name
  moduleName.value = ''
  nextTick(() => document.getElementById(`modules.${name}.description`)?.focus())
}

function review() {
  if (!canReview.value || reviewing.value) return
  reviewing.value = true
  discarding.value = false
  nextTick(() => heading.value?.focus())
}

function back() {
  if (props.saving) return
  reviewing.value = false
  nextTick(() => reviewButton.value?.focus())
}

function resetDraft() {
  discard()
  moduleName.value = ''
  discarding.value = false
  nextTick(() => heading.value?.focus())
}

function cancelDiscard() {
  discarding.value = false
  nextTick(() => discardButton.value?.focus())
}
</script>

<template>
  <form class="settings-form" autocomplete="off" novalidate @submit.prevent="review"
    @keydown.esc="reviewing ? back() : discarding && cancelDiscard()">
    <div class="settings-destination">
      <span>{{ global ? 'Global file' : 'Workspace file' }}</span>
      <code>{{ target }}</code>
    </div>

    <div class="ts-layers" :class="{ 'ts-layers--review': reviewing }">
      <nav v-if="!reviewing" class="tools" aria-label="Settings sections">
        <button v-for="item in sections" :key="item.key" type="button" :data-section="item.key"
          :aria-current="section === item.key ? 'true' : undefined" @click="select(item.key)">
          {{ item.label }}
          <small v-if="changesIn(item.key)" :aria-label="`${changesIn(item.key)} changes`">{{ changesIn(item.key) }}</small>
        </button>
        <label class="section-select">Section
          <select :value="section" @change="select(($event.target as HTMLSelectElement).value as Section)">
            <option v-for="item in sections" :key="item.key" :value="item.key">
              {{ item.label }}{{ changesIn(item.key) ? ` (${changesIn(item.key)})` : '' }}
            </option>
          </select>
        </label>
      </nav>

      <h2 ref="heading" class="title" tabindex="-1">{{ title }}</h2>
      <p v-if="reviewing" class="scope">
        {{ global ? 'These changes apply to workspaces that inherit these settings.' : 'Only this workspace will change. Global settings stay the same.' }}
      </p>
      <p v-else-if="selectedStarter" class="scope">
        {{ selectedStarter.key === 'init' ? 'Base layers for new workspaces.' : selectedStarter.key === 'new' ? 'Template for new sites.' : 'Template for new layers.' }}
        Existing checkouts stay as they are.
      </p>
      <p v-else-if="section === 'modules'" class="scope">Define the modules offered when creating a site. Adding a name here does not install its layer.</p>
      <p v-else-if="section === 'defaults'" class="scope">Choose which modules start selected for new sites. Getting Started also requires Content and Auth.</p>

      <ConfigReview v-if="reviewing" class="work" :global="global" :changes="model.changes" :edit="edit()" :blocked-starters="blockedStarters" />
      <fieldset v-else class="work" :disabled="disabled" :aria-label="title">
        <template v-if="section === 'general'">
          <SettingField :field="model.root" :hint="global
            ? 'Use an absolute path to prefill the workspace form. Leave the dot to choose a folder each time.'
            : 'Use an absolute path or . for the current directory. Changing this value never moves the workspace.'">
            <template #default="{ attributes }">
              <input v-bind="{ ...attributes, name: 'defaultRoot' }" v-model="model.root.value" spellcheck="false" autocapitalize="off">
            </template>
          </SettingField>
          <SettingField :field="model.runtime" group hint="You can choose again when creating a site. Existing sites keep their runtime.">
            <div class="coding-tools" role="radiogroup" aria-labelledby="workspace.runtime-label" aria-describedby="workspace.runtime-note">
              <label v-for="(label, value) in runtimeLabels" :key="value">
                <input v-model="model.runtime.value" type="radio" name="runtime" :value="value">
                {{ label }}
              </label>
            </div>
          </SettingField>
          <SettingField v-if="model.tool" :field="model.tool" group>
            <div class="coding-tools" role="radiogroup" aria-labelledby="agent.provider-label" aria-describedby="tool-instructions">
              <label v-for="(label, value) in toolLabels" :key="value">
                <input v-model="model.tool.value" type="radio" name="provider" :value="value">
                {{ label }}
              </label>
            </div>
            <p v-if="model.tool.value === 'off'" id="tool-instructions" class="setting__note">
              Optional. You can build a site and preview existing components without a coding tool.
            </p>
            <template v-else>
              <p id="tool-instructions" class="setting__note">
                {{ model.tool.value === 'codex' ? 'Use the local Codex CLI signed in with ChatGPT. Codex works in the selected site.' : 'Use your local Claude Code subscription. Review the Vue source before CouchFusion writes it.' }}
                Generation sends your request and component context to the provider and uses your plan.
              </p>
              <div class="tool-check">
                <button type="button" class="ts-button ts-button--secondary" data-test="check-tool" :disabled="checking" @click="checkConnection">
                  {{ checking ? 'Checking…' : connection ? 'Check again' : 'Check connection' }}
                </button>
                <div class="setting__note" aria-live="polite">
                  <p v-if="connection?.available" class="tool-success">Signed in · {{ toolLabels[model.tool.value] }} {{ connection.version }}</p>
                  <template v-else>
                    <p v-if="connection" class="settings-error">{{ connection.problem || 'Sign in on this machine and check again.' }}</p>
                    <p>Sign in locally with <code>{{ model.tool.value === 'codex' ? 'codex login' : 'claude auth login' }}</code>.</p>
                  </template>
                </div>
              </div>
              <p v-if="needsCheck" class="setting__note">Check your sign-in before saving, or choose Off to skip this step.</p>
            </template>
          </SettingField>
          <details class="defaults-summary">
            <summary>Creation defaults</summary>
            <button v-for="item in model.starters" :key="item.key" type="button" @click="select(item.key)">
              <span>{{ starterLabels[item.key] }}</span><strong>{{ item.branch.value }}</strong>
            </button>
            <button type="button" @click="select('defaults')">
              <span>Default modules</span><strong>{{ displayValue(model.selection.value) }}</strong>
            </button>
          </details>
        </template>

        <template v-else-if="selectedStarter">
          <SettingField v-slot="{ attributes }" :field="selectedStarter.url" hint="Paste the clone URL without tokens or passwords. Changing the protocol does not rewrite it.">
            <input v-bind="attributes" v-model="selectedStarter.url.value" spellcheck="false" autocapitalize="off">
          </SettingField>
          <SettingField v-slot="{ attributes }" :field="selectedStarter.branch">
            <input v-bind="attributes" v-model="selectedStarter.branch.value" spellcheck="false" autocapitalize="off">
          </SettingField>
          <SettingField v-slot="{ attributes }" :field="selectedStarter.protocol">
            <select v-bind="attributes" v-model="selectedStarter.protocol.value">
              <option value="https">HTTPS</option>
              <option value="ssh">SSH</option>
            </select>
          </SettingField>
          <SettingField v-slot="{ attributes }" :field="selectedStarter.auth">
            <label class="settings-check">
              <input v-bind="attributes" v-model="selectedStarter.auth.value" type="checkbox">
              Ask for credentials on HTTPS clones in the CLI
            </label>
          </SettingField>
          <p v-if="blockedStarters.includes(starterLabels[selectedStarter.key])" class="settings-warning">
            Web creation will stop before cloning. Turn off terminal prompts and use a local Git credential helper to create from the browser.
          </p>
        </template>

        <template v-else-if="section === 'modules'">
          <div class="module-add">
            <label for="moduleName" class="setting__label">New module ID</label>
            <div>
              <input id="moduleName" v-model="moduleName" name="moduleName" placeholder="search" autocapitalize="off"
                spellcheck="false" aria-describedby="module-note" @keydown.enter.prevent="add">
              <button type="button" data-test="add-module" :disabled="Boolean(moduleError)" class="ts-button ts-button--secondary" @click="add">Add module</button>
            </div>
            <p id="module-note" :class="moduleName && moduleError ? 'settings-error' : 'setting__note'">
              {{ moduleName && moduleError ? moduleError : 'Use the folder name of the layer.' }}
            </p>
          </div>
          <div class="module-list">
            <div v-for="item in model.modules" :key="item.name" class="module-entry">
              <div v-if="item.removed" class="module-remove">
                <span>{{ item.name }} will be removed</span>
                <button type="button" class="settings-link" @click="restoreModule(item.name)">Undo removal</button>
              </div>
              <template v-else>
                <button type="button" :aria-expanded="expanded === item.name" class="module-open"
                  @click="expanded = expanded === item.name ? '' : item.name">
                  <strong>{{ item.name }}</strong>
                  <span>{{ item.added ? 'New module' : item.description.value || item.extend.value }}</span>
                  <span>{{ expanded === item.name ? 'Close' : item.readOnly ? 'View' : 'Edit' }}</span>
                </button>
                <div v-if="expanded === item.name && item.readOnly" class="module-fields">
                  <p class="scope">Read only. This module ID uses characters that require editing the configuration file directly.</p>
                  <dl class="review-list">
                    <div><dt>Description</dt><dd>{{ item.description.value || 'Empty' }}</dd></div>
                    <div><dt>Extends</dt><dd>{{ item.extend.value || 'Empty' }}</dd></div>
                  </dl>
                </div>
                <div v-else-if="expanded === item.name" class="module-fields">
                  <SettingField v-slot="{ attributes }" :field="item.description" label="Description">
                    <textarea v-bind="attributes" v-model="item.description.value" rows="2" />
                  </SettingField>
                  <SettingField v-slot="{ attributes }" :field="item.extend" label="Extends" :hint="`Leave blank to use @layers/${item.name} in the setup notes.`">
                    <input v-bind="attributes" v-model="item.extend.value" spellcheck="false" autocapitalize="off">
                  </SettingField>
                  <div v-if="item.removable" class="module-remove">
                    <button type="button" class="settings-link" :disabled="model.selection.value.includes(item.name)" @click="removeModule(item.name)">
                      Remove {{ item.name }}
                    </button>
                    <span v-if="model.selection.value.includes(item.name)">Deselect it in Default modules first.</span>
                  </div>
                </div>
              </template>
            </div>
          </div>
        </template>

        <template v-else-if="section === 'defaults'">
          <SettingField :field="model.selection" group label="Selected by default">
            <div class="selection-list-settings" role="group" :aria-labelledby="model.selection.path + '-label'" :aria-describedby="model.selection.path + '-note'">
              <template v-for="item in model.modules" :key="item.name">
                <label v-if="!item.removed" class="settings-check">
                  <input v-model="model.selection.value" type="checkbox" :value="item.name">
                  <span><strong>{{ item.name }}</strong><small>{{ item.description.value || item.extend.value }}</small></span>
                </label>
              </template>
            </div>
          </SettingField>
        </template>
      </fieldset>

      <div v-if="!reviewing && (model.errors.length || moduleName || (needsCheck && section !== 'general'))" class="detail">
        <button v-if="needsCheck && section !== 'general'" type="button" class="settings-link" @click="select('general')">Check your coding tool in General before review.</button>
        <button v-for="item in model.errors.filter(entry => entry.section !== section)" :key="item.path"
          type="button" class="settings-link" @click="select(item.section)">Check {{ item.label }} in {{ sections.find(s => s.key === item.section)?.label }}</button>
        <button v-if="moduleName" type="button" class="settings-link" @click="select('modules')">Add or clear the new module ID before review.</button>
      </div>

      <div class="actions">
        <template v-if="reviewing">
          <button type="button" class="ts-button ts-button--secondary" :disabled="saving" @click="back">Back</button>
          <button data-test="confirm-config" class="ts-button" type="button" :disabled="!canReview" @click="canReview && emit('save', edit())">
            {{ saving ? 'Saving…' : setupMode ? 'Save and continue' : global ? 'Save global settings' : 'Save override' }}
          </button>
        </template>
        <template v-else-if="discarding">
          <span>Discard all unsaved changes?</span>
          <button type="button" class="settings-link" @click="cancelDiscard">Keep editing</button>
          <button type="button" class="ts-button" @click="resetDraft">Discard all</button>
        </template>
        <template v-else>
          <span v-if="!setupMode || count" class="change-summary" aria-live="polite">{{ count ? `${count} unsaved ${count === 1 ? 'change' : 'changes'}` : 'No changes' }}</span>
          <button v-if="dirty" ref="discardButton" class="settings-link" type="button" :disabled="disabled" @click="discarding = true">Discard</button>
          <button v-if="setupMode && !dirty" data-test="continue-settings" type="button" class="ts-button" :disabled="disabled || checking" @click="emit('continue')">Continue with these settings</button>
          <button v-else ref="reviewButton" type="submit" class="ts-button" :disabled="!canReview">Review changes</button>
        </template>
      </div>
    </div>
  </form>
</template>
