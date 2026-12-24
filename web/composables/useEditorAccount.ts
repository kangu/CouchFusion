import { computed, reactive, watch } from 'vue'

export interface EditorAccount {
  mode: 'create' | 'existing'
  username: string
  password: string
}

export const editorChoices = {
  create: 'Create a new editor',
  existing: 'Use an existing account',
  later: 'Configure later',
}

export function supportsEditor(modules: string[]) {
  return modules.includes('auth') && modules.includes('content')
}

/** Keep credentials in the current form only. The confirmation never leaves it. */
export function useEditorAccount() {
  const fields = reactive({
    mode: 'create' as keyof typeof editorChoices,
    username: '',
    password: '',
    confirmation: '',
  })
  const usernameValid = computed(() => /^[a-zA-Z0-9][a-zA-Z0-9._@+-]{0,63}$/.test(fields.username.trim()))
  const passwordValid = computed(() => Boolean(fields.password.trim()) &&
    (fields.mode === 'existing' || Array.from(fields.password).length >= 12))
  const mismatch = computed(() => fields.mode === 'create' && fields.password !== fields.confirmation)
  const valid = computed(() => fields.mode === 'later' || (usernameValid.value && passwordValid.value && !mismatch.value))

  function clear() {
    fields.username = ''
    fields.password = ''
    fields.confirmation = ''
  }
  watch(() => fields.mode, clear, { flush: 'sync' })

  function take(): EditorAccount | undefined {
    if (!valid.value || fields.mode === 'later') return
    const account = { mode: fields.mode, username: fields.username.trim(), password: fields.password }
    clear()
    return account
  }

  return reactive({ fields, usernameValid, passwordValid, mismatch, valid, clear, take })
}
