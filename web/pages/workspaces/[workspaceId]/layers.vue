<script setup lang="ts">
definePageMeta({ middleware: 'workspace', key: route => route.path })
const {
  workspace, error, load, local, expired,
  wizard, busy, submitError, create, effective, settingsError, reloadSettings,
} = useWorkspaceInventory('layers')
</script>

<template>
  <section class="page-sheet">
    <header class="page-header">
      <div><p class="eyebrow">Reusable foundations</p><h1>Layers</h1></div>
      <button v-if="local" :disabled="!effective" class="compact-button compact-button--primary"
        type="button" @click="wizard = true">Create layer</button>
    </header>
    <p v-if="settingsError" role="alert" class="notice notice--error">
      {{ settingsError }} <button type="button" class="compact-button" @click="reloadSettings">Reload configuration</button>
    </p>
    <p v-if="error" role="alert" class="notice notice--error">
      {{ error }} <button type="button" class="compact-button" @click="load">Reload layers</button>
    </p>
    <p v-else-if="!workspace" role="status">Loading layers…</p>
    <div v-else-if="workspace.layers.length" class="card-grid">
      <article v-for="layer in workspace.layers" :key="layer.id" class="site-card">
        <p class="eyebrow">Nuxt layer</p><h2>{{ layer.name }}</h2><code>{{ layer.root }}</code>
      </article>
    </div>
    <div v-else class="empty-state">
      <h2>No shared layers.</h2>
      <p v-if="local">Create a layer from the configured starter.</p>
    </div>
  </section>
  <LayerWizard v-if="wizard && effective && (local || expired)" open :expired="expired" :busy="busy" :error="submitError"
    :default-branch="effective.config.repos.create_layer?.branch" @close="wizard = false" @submit="create" />
</template>
