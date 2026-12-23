<script setup lang="ts">
definePageMeta({ middleware: 'workspace', key: route => route.path })
const route = useRoute()
</script>

<template>
  <ConfigSettings :workspace-id="String(route.params.workspaceId)" />
</template>
