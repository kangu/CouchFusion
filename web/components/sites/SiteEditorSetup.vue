<script setup lang="ts">
import { ref } from 'vue'
import { useEditorAccount } from '../../composables/useEditorAccount'
import ProvisionDialog from '../provision/ProvisionDialog.vue'
import EditorAccountFields from '../provision/EditorAccountFields.vue'

const props = defineProps<{ sitePath: string; siteName: string }>()
const api = useApi()
const editor = useEditorAccount()
const open = ref(false)
const busy = ref(false)
const consent = ref(false)
const error = ref('')
const result = ref('')

function close() {
  open.value = false
  consent.value = false
  error.value = ''
  editor.fields.mode = 'create'
  editor.clear()
}

async function submit() {
  if (!consent.value || busy.value) return
  const account = editor.take()
  if (!account) return
  busy.value = true
  error.value = ''
  try {
    await api.post(`${props.sitePath}/editor`, { editor: account, useSiteLogin: true })
    result.value = account.mode === 'create' ? 'Editor created and sign-in verified.' : 'Editor sign-in verified.'
    close()
  } catch (cause) {
    error.value = cause instanceof Error ? cause.message : 'Could not set up the editor. Check local CouchDB and try again.'
  } finally {
    busy.value = false
  }
}
</script>

<template>
  <div class="site-editor">
    <button class="compact-button" type="button" data-action="setup-editor" @click="open = true; result = ''">Set up editor</button>
    <p v-if="result" role="status">{{ result }}</p>
    <ProvisionDialog v-if="open" title="Set up editor" :busy="busy" :error="error" @close="close">
      <h2>Set up editor for {{ siteName }}</h2>
      <form autocomplete="off" @submit.prevent="submit">
        <EditorAccountFields :account="editor" :busy="busy" />
        <label class="check-row consent">
          <input v-model="consent" type="checkbox" name="useSiteLogin" required :disabled="busy">
          Use this site’s saved local CouchDB login for this request.
        </label>
        <div class="button-row">
          <button type="button" class="compact-button" :disabled="busy" @click="close">Cancel</button>
          <button type="submit" class="compact-button compact-button--primary" :disabled="!consent || !editor.valid || busy">
            {{ busy ? 'Checking…' : editor.fields.mode === 'create' ? 'Create editor' : 'Verify account' }}
          </button>
        </div>
      </form>
    </ProvisionDialog>
  </div>
</template>

<style scoped>
.site-editor { margin-top: 1rem; }
.site-editor :deep(.dialog) { padding: clamp(1.25rem, 3vw, 1.65rem); }
.site-editor h2 { margin: 0 1.75rem 1rem 0; font: 650 1.4rem/1.2 var(--body); text-transform: none; }
.site-editor form { gap: .85rem; }
.site-editor .editor-fields { gap: .8rem; }
.site-editor :deep(.editor-choices) {
  grid-template-columns: repeat(auto-fit, minmax(min(100%, 13rem), 1fr));
  column-gap: 1rem;
}
.site-editor .button-row { justify-content: flex-end; flex-wrap: wrap; }
.site-editor .button-row button { font: 600 .95rem/1.3 var(--body); letter-spacing: normal; text-transform: none; }
.site-editor > p { margin: .65rem 0 0; color: #0e605a; font: 500 .9rem/1.45 var(--body); }
.site-editor .consent { font: 500 .95rem/1.4 var(--body); text-transform: none; letter-spacing: normal; cursor: pointer; }
.site-editor .consent input { flex: none; width: 1.15rem; height: 1.15rem; accent-color: #0e605a; }
</style>
