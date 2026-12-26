<script setup lang="ts">
import ProvisionDialog from './ProvisionDialog.vue'
import SiteProvisionForm from './SiteProvisionForm.vue'
import type { SiteFormValue } from './SiteProvisionForm.vue'
import type { SiteRuntime } from '../../types/api'
withDefaults(defineProps<{ open: boolean; modules?: string[]; busy?: boolean; expired?: boolean; error?: string; requiredModules?: string[]; defaultModules?: string[]; defaultBranch?: string | undefined; defaultRuntime?: SiteRuntime | undefined; starterUrl?: string | undefined }>(), {
  modules: () => [],
  defaultModules: () => [],
  requiredModules: () => [],
})
const emit = defineEmits<{ close: []; submit: [value: SiteFormValue] }>()
</script>

<template>
  <ProvisionDialog v-if="open" title="Create a site" :busy="busy" :error="error" @close="emit('close')">
    <SiteProvisionForm :modules="modules" :default-modules="defaultModules" :default-branch="defaultBranch" :expired="expired"
      :default-runtime="defaultRuntime" :starter-url="starterUrl" :required-modules="requiredModules" :busy="busy" @submit="emit('submit', $event)" />
  </ProvisionDialog>
</template>
