<script setup lang="ts">
import { workspaceActivityKey } from '../../../../composables/useNavigationData'
import { siteStatus } from '../../../../utils/navigation'
import { siteRuntimeLabel } from '../../../../utils/configuration'
import '../../../../assets/css/studio-sites.css'

definePageMeta({ middleware: 'workspace', key: route => route.path })
const {
  id, workspace, error, load, local, expired,
  wizard, busy, submitError, create, effective, settingsError, reloadSettings,
} = useWorkspaceInventory('sites')

const activity = inject(workspaceActivityKey)
const covers = ['house', 'flowers', 'lamp']
const filters = ['All sites', 'Running', 'Idle'] as const
const filter = ref<typeof filters[number]>('All sites')
const rows = computed(() => (workspace.value?.sites ?? []).map((site, mark) => {
  const root = workspace.value?.root.replaceAll('\\', '/').replace(/\/$/, '') + '/'
  const path = site.root.replaceAll('\\', '/')
  return {
    site, mark,
    path: path.startsWith(root) ? path.slice(root.length) : site.root,
    status: siteStatus(activity?.value, site.id),
  }
}))
const matching = computed(() => filter.value === 'All sites' || !activity?.value
  ? rows.value : rows.value.filter(row => row.status.label === filter.value))
</script>

<template>
  <section class="studio-sites">
    <nav v-if="workspace" class="sites-crumb" aria-label="Breadcrumb">
      <NuxtLink :to="`/workspaces/${encodeURIComponent(id)}`">{{ workspace.name }}</NuxtLink>
      <StudioIcon name="right" :size="13" />
      <span aria-current="page">Sites</span>
    </nav>
    <div class="sites-body">
      <header class="sites-heading">
        <h1>Sites</h1>
        <button v-if="local" :disabled="!effective" class="sites-create" type="button" @click="wizard = true">
          <StudioIcon name="plus" :size="16" />Create site
        </button>
      </header>
      <p v-if="settingsError" role="alert" class="notice notice--error">
        {{ settingsError }} <button type="button" class="compact-button" @click="reloadSettings">Reload configuration</button>
      </p>
      <p v-if="error" role="alert" class="notice notice--error">
        {{ error }} <button type="button" class="compact-button" @click="load">Reload sites</button>
      </p>
      <p v-else-if="!workspace" role="status">Loading sites…</p>
      <template v-else-if="rows.length">
        <div v-if="activity" class="sites-filters" role="group" aria-label="Filter sites">
          <button v-for="name in filters" :key="name" type="button" :aria-pressed="filter === name" @click="filter = name">
            {{ name }} <span>{{ name === 'All sites' ? rows.length : rows.filter(row => row.status.label === name).length }}</span>
          </button>
        </div>
        <NuxtLink v-for="{ site, path, mark, status } in matching" :key="site.id" class="sites-row"
          :to="`/workspaces/${encodeURIComponent(id)}/sites/${encodeURIComponent(site.id)}`">
          <img loading="lazy" width="198" height="118" alt="" :src="`/art/${covers[mark % covers.length]}.svg`">
          <div class="sites-desc">
            <h2><SiteMark :index="mark" />{{ site.name }}</h2>
            <code :title="site.root">{{ path }}</code>
            <p>{{ site.modules.join(' · ') || 'No modules' }}</p>
            <small>{{ siteRuntimeLabel(site) }} · {{ !site.dependenciesInstalled ? 'Install required' : site.homepage?.template === 'pending' ? 'Choose a homepage' : 'Dependencies installed' }}</small>
          </div>
          <div v-if="status.label !== 'Unknown'" class="sites-state" :class="{ 'is-running': status.label === 'Running' }">
            <span>{{ status.label }}</span><code v-if="status.port">:{{ status.port }}</code>
          </div>
          <StudioIcon name="right" :size="17" />
        </NuxtLink>
        <p v-if="!matching.length" class="sites-empty">{{ filter === 'Running' ? 'No sites are running.' : 'No sites are idle.' }}</p>
      </template>
      <div v-else class="empty-state">
        <h2>No sites found.</h2>
        <p v-if="local">Create a site from the configured starter.</p>
      </div>
    </div>
  </section>
  <SiteWizard v-if="wizard && effective && (local || expired)" open :expired="expired" :busy="busy" :error="submitError"
    :default-runtime="effective.config.workspace.runtime"
    :starter-url="effective.config.repos.new?.url"
    :default-branch="effective.config.repos.new?.branch" :modules="Object.keys(effective.config.modules)"
    :default-modules="effective.config.prompts.defaultLayerSelection" @close="wizard = false" @submit="create" />
</template>
