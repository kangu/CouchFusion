<script setup lang="ts">
import { onBeforeUnmount, onMounted, ref, watch } from 'vue'

const props = defineProps<{ title: string; busy?: boolean; error?: string | undefined }>()
const emit = defineEmits<{ close: [] }>()
const dialog = ref<HTMLDialogElement>()
const notice = ref<HTMLElement>()
watch(() => props.error, () => notice.value?.focus(), { flush: 'post' })

function dismiss() {
  if (!props.busy) emit('close')
}

onMounted(() => {
  if (!dialog.value?.isConnected) return
  dialog.value.showModal()
  dialog.value.querySelector<HTMLInputElement>('input:not(:disabled)')?.focus()
})
onBeforeUnmount(() => dialog.value?.close())
</script>

<template>
  <dialog ref="dialog" class="provision-dialog" :aria-label="title" @cancel.prevent="dismiss" @click.self="dismiss">
    <div class="dialog">
      <button class="dialog__close" type="button" aria-label="Close" :disabled="busy" @click="dismiss">×</button>
      <p v-if="error" ref="notice" role="alert" class="notice notice--error" tabindex="-1">{{ error }}</p>
      <slot />
    </div>
  </dialog>
</template>

<style scoped>
.provision-dialog {
  position: fixed;
  inset: 0;
  width: 100%;
  height: 100dvh;
  max-width: none;
  max-height: none;
  margin: 0;
  border: 0;
  padding: 1rem;
  background: transparent;
}
.provision-dialog[open] { display: grid; place-items: center; grid-template-columns: minmax(0, 1fr); overflow-y: auto; }
.provision-dialog::backdrop { background: rgba(5,8,7,.78); backdrop-filter: blur(8px); }
.dialog { overflow-wrap: anywhere; }
.dialog :deep(:focus-visible) { outline: 2px solid #09645f; outline-offset: 3px; }
</style>
