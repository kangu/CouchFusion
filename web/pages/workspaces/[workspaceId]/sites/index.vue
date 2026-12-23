<script setup lang="ts">
definePageMeta({ middleware: 'workspace', key: route => route.path })
const {
  id, workspace, error, load, local, expired,
  wizard, busy, submitError, create, effective, settingsError, reloadSettings,
} = useWorkspaceInventory('sites')
</script>

<template>
  <section class="page-sheet">
    <header class="page-header">
      <div>
        <p class="eyebrow">Workspace inventory</p>
        <h1>Sites</h1>
        <p>Applications in this workspace’s <code>apps/</code> directory.</p>
      </div>
      <button v-if="local" :disabled="!effective" class="compact-button compact-button--primary"
        type="button" @click="wizard = true">Create site</button>
    </header>
    <p v-if="settingsError" role="alert" class="notice notice--error">
      {{ settingsError }} <button type="button" class="compact-button" @click="reloadSettings">Reload configuration</button>
    </p>
    <p v-if="error" role="alert" class="notice notice--error">
      {{ error }} <button type="button" class="compact-button" @click="load">Reload sites</button>
    </p>
    <p v-else-if="!workspace" role="status">Loading sites…</p>
    <div v-else-if="workspace.sites.length" class="card-grid">
      <NuxtLink v-for="site in workspace.sites" :key="site.id" class="site-card"
        :to="`/workspaces/${id}/sites/${encodeURIComponent(site.id)}`">
        <p class="eyebrow">{{ site.packageManager || 'Package manager unknown' }}</p>
        <h2>{{ site.name }}</h2>
        <code>{{ site.root }}</code>
        <div class="chip-row"><span v-for="module in site.modules" :key="module">{{ module }}</span></div>
        <small>{{ site.dependenciesInstalled ? 'Dependencies installed' : 'Install required' }} →</small>
      </NuxtLink>
    </div>
    <div v-else class="empty-state">
      <h2>No sites found.</h2>
      <p v-if="local">Create a site from the configured starter.</p>
    </div>
  </section>
  <SiteWizard v-if="wizard && effective && (local || expired)" open :expired="expired" :busy="busy" :error="submitError"
    :default-branch="effective.config.repos.new?.branch" :modules="Object.keys(effective.config.modules)"
    :default-modules="effective.config.prompts.defaultLayerSelection" @close="wizard = false" @submit="create" />
</template>
