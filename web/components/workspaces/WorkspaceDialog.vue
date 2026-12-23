<script setup lang="ts">
import ProvisionDialog from '../provision/ProvisionDialog.vue'
import WorkspaceForm from './WorkspaceForm.vue'
import type { WorkspaceFormValue } from './WorkspaceForm.vue'
defineProps<{ open: boolean; mode: 'register' | 'initialize'; busy?: boolean; error?: string; defaultRoot?: string | undefined; defaultBranch?: string | undefined }>()
const emit = defineEmits<{ close: []; submit: [payload: WorkspaceFormValue] }>()
function submit(value: WorkspaceFormValue) { emit('submit', value) }
</script>

<template>
  <ProvisionDialog v-if="open" :title="mode === 'register' ? 'Register workspace' : 'Initialize workspace'"
    :busy="busy" :error="error" @close="emit('close')">
    <WorkspaceForm :mode="mode" :busy="busy" :default-root="defaultRoot" :default-branch="defaultBranch" @submit="submit" />
  </ProvisionDialog>
</template>
