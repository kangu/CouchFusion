<script setup lang="ts">
import { useId } from 'vue'
import { editorChoices, type useEditorAccount } from '../../composables/useEditorAccount'

defineProps<{
  account: ReturnType<typeof useEditorAccount>
  allowLater?: boolean
  busy?: boolean
}>()
const id = useId()
</script>

<template>
  <div class="editor-fields">
    <fieldset class="editor-choices" :disabled="busy">
      <legend>Content Builder sign-in</legend>
      <template v-for="(label, mode) in editorChoices" :key="mode">
        <label v-if="mode !== 'later' || allowLater" class="editor-choice">
          <input v-model="account.fields.mode" type="radio" name="editorMode" :value="mode">
          {{ label }}
        </label>
      </template>
    </fieldset>
    <p v-if="account.fields.mode === 'later'">
      You can still run the site. Choose <strong>Set up editor</strong> in the site workbench when you’re ready to edit.
    </p>
    <template v-else>
      <p v-if="account.fields.mode === 'create'">
        Use this account to write and publish pages on this site. It won’t have administrator access.
      </p>
      <p v-else>We’ll check this site’s username, password and editing permissions. The account won’t change.</p>
      <div>
        <label>Editor username
          <input v-model="account.fields.username" name="editorUsername" autocomplete="username"
            :disabled="busy" autocapitalize="off" spellcheck="false" maxlength="64" required
            :aria-describedby="`${id}-username`" :aria-invalid="Boolean(account.fields.username && !account.usernameValid)">
        </label>
        <small :id="`${id}-username`" :class="{ 'field-error': account.fields.username && !account.usernameValid }">
          {{ account.fields.username && !account.usernameValid ? 'Start with a letter or digit. Use letters, digits or . _ @ + -' : 'Enter the short name. CouchFusion adds the site prefix.' }}
        </small>
      </div>
      <div>
        <label>Editor password
          <input v-model="account.fields.password" type="password" name="editorPassword" required :disabled="busy"
            :autocomplete="account.fields.mode === 'create' ? 'new-password' : 'current-password'"
            :aria-invalid="Boolean(account.fields.password && !account.passwordValid)" :aria-describedby="`${id}-password`">
        </label>
        <small :id="`${id}-password`" :class="{ 'field-error': account.fields.password && !account.passwordValid }">
          {{ account.fields.mode === 'create' ? 'Use at least 12 characters. Save this password in your password manager.' : 'Use the password you normally enter on this site.' }}
        </small>
      </div>
      <div v-if="account.fields.mode === 'create'">
        <label>Confirm editor password
          <input v-model="account.fields.confirmation" type="password" name="editorConfirm" required
            :disabled="busy" autocomplete="new-password" :aria-describedby="`${id}-confirm`"
            :aria-invalid="Boolean(account.fields.confirmation && account.mismatch)">
        </label>
        <small v-show="account.fields.confirmation && account.mismatch" :id="`${id}-confirm`" class="field-error" aria-live="polite">
          Passwords don’t match.
        </small>
      </div>
    </template>
  </div>
</template>

<style scoped>
.editor-fields { display: grid; grid-template-columns: minmax(0, 1fr); gap: 1rem; min-width: 0; }
.editor-fields .editor-choices { gap: 0; margin: 0; padding: .5rem 1rem; border: 1px solid var(--line-paper); min-width: 0; }
.editor-fields legend, .editor-fields label {
  font: 600 .95rem/1.35 var(--studio-ui, var(--body));
  letter-spacing: normal;
  text-transform: none;
  color: var(--ink);
}
.editor-fields label.editor-choice {
  display: flex;
  align-items: center;
  gap: .75rem;
  min-height: 2.8rem;
  cursor: pointer;
  font-weight: 450;
}
.editor-fields label.editor-choice:has(:checked) { color: #0e605a; font-weight: 650; }
.editor-fields .editor-choices .editor-choice input[type="radio"] {
  width: 1.15rem;
  height: 1.15rem;
  margin: 0;
  padding: 0;
  flex: none;
  accent-color: #0e605a;
}
.editor-fields label input:not([type="radio"]) { min-width: 0; min-height: 2.8rem; font: 400 1rem/1.35 var(--body); }
.editor-fields input[aria-invalid="true"] { border-color: var(--danger); }
.editor-fields p, .editor-fields small { margin: 0; font: 400 .93rem/1.45 var(--body); }
.editor-fields p, .editor-fields small:not(.field-error) { color: #475651; }
.editor-fields small { display: block; margin-top: .4rem; font-size: .85rem; }
</style>
