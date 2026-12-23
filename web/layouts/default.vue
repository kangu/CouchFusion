<script setup lang="ts">
import { useEventListener, useLocalStorage, useMediaQuery } from '@vueuse/core'
import type { NavigationItem, SiteLink } from '../types/navigation'
import { useNavigationData, workspaceActivityKey } from '../composables/useNavigationData'
import { siteStatus } from '../utils/navigation'
import NavigationDialog from '../components/navigation/NavigationDialog.vue'
import '../assets/css/studio.css'

useHead({ link: [{ rel: 'stylesheet', href: '/fonts/figtree/font.css' }] })
const route = useRoute()
const onboarding = useOnboarding()
const bootstrap = useBootstrap()
const session = useApiSession()
const selection = useWorkspace()
const { id, workspace, inventory, inventoryError, activity, unavailable, retry } = useNavigationData()
provide(workspaceActivityKey, activity)
const mobile = useMediaQuery('(max-width: 880px)')
const collapsed = useLocalStorage('couchfusion.sidebar.collapsed', false)
const dark = useLocalStorage('couchfusion.sidebar.dark', false)
const treeOpen = ref(true)
const menuOpen = ref(false)
const visible = computed(() => mobile.value ? menuOpen.value : !collapsed.value)
const menuButton = ref<HTMLButtonElement>()
const sidebar = ref<HTMLElement>()
const dialog = ref<InstanceType<typeof NavigationDialog>>()
const panel = ref<'switch' | 'search'>()
const origin = computed(() => import.meta.client ? window.location.hostname : '')
const connected = computed(() => !!bootstrap.state.value && !session.expired.value)
const cover = computed(() => Math.max(0, selection.workspaces.value.findIndex(entry => entry.id === id.value)) % 4)
const serverName = computed(() => {
  if (session.expired.value) return 'Session expired'
  if (bootstrap.error.value) return 'Connection unavailable'
  if (bootstrap.isLocal.value) return 'Local workbench'
  if (bootstrap.isManaged.value) return 'Managed workbench'
  return bootstrap.state.value ? 'Workbench' : 'Connecting…'
})
const base = computed(() => id.value ? `/workspaces/${encodeURIComponent(id.value)}` : '')
const scope = computed<NavigationItem[]>(() => base.value ? [
  { icon: 'overview', label: 'Overview', to: base.value },
  { icon: 'sites', label: 'Sites', to: base.value + '/sites', count: inventory.value?.sites.length },
  { icon: 'layers', label: 'Layers', to: base.value + '/layers', count: inventory.value?.layers.length },
  ...bootstrap.isLocal.value ? [{ icon: 'configuration' as const, label: 'Configuration', to: base.value + '/config' }] : [],
] : [])
const activityLink: NavigationItem = { icon: 'activity', label: 'Activity', to: '/activity' }
const pages = computed<NavigationItem[]>(() => {
  const links: NavigationItem[] = [
    { icon: 'workspaces', label: 'Workspaces', to: '/' },
    { icon: 'system', label: 'System', to: '/system' },
  ]
  if (!bootstrap.isLocal.value) links.push(activityLink)
  if (bootstrap.has('services')) links.push({ icon: 'local', label: 'Services', to: '/services' })
  if (bootstrap.isLocal.value) links.push({
    icon: 'getting', label: onboarding.state.value?.status === 'paused' ? 'Resume setup' : 'Getting started', to: '/getting-started',
  })
  return links
})
const searchable = computed(() => {
  const links: NavigationItem[] = [...scope.value, ...pages.value]
  if (bootstrap.isLocal.value) links.push(activityLink, { icon: 'settings', label: 'Settings', to: '/settings' })
  return links
})
const sites = computed<SiteLink[]>(() => (inventory.value?.sites ?? []).map((site, mark) => {
  const state = siteStatus(activity.value, site.id)
  return {
    label: site.name, mark, to: `${base.value}/sites/${encodeURIComponent(site.id)}`,
    status: state.label, port: state.port,
  }
}))

watch(bootstrap.isLocal, (local) => {
  if (local) void onboarding.load().catch(() => undefined)
}, { immediate: true })
watch([id, () => route.params.siteId], () => { treeOpen.value = true })
watch([() => route.fullPath, mobile], () => {
  menuOpen.value = false
  dialog.value?.close()
})
watch(() => route.path, async () => {
  await nextTick()
  sidebar.value?.querySelector<HTMLElement>('.studio-scroll [aria-current="page"]')?.scrollIntoView({ block: 'nearest' })
})

function closeMenu() {
  if (!menuOpen.value) return
  menuOpen.value = false
  nextTick(() => menuButton.value?.focus())
}

function dismissCurrentLink(event: MouseEvent) {
  if (!menuOpen.value || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return
  if (event.target instanceof Element && event.target.closest('a[aria-current="page"]')) closeMenu()
}

async function toggleMenu() {
  if (mobile.value && menuOpen.value) return closeMenu()
  if (mobile.value) menuOpen.value = true
  else collapsed.value = !collapsed.value
  await nextTick()
  if (!visible.value) menuButton.value?.focus()
  else {
    const active = sidebar.value?.querySelector<HTMLElement>('.studio-scroll [aria-current="page"]')
    if (mobile.value && active?.getClientRects().length) active.focus()
    else sidebar.value?.querySelector<HTMLButtonElement>('.nav-fold')?.focus()
  }
}

function openPanel(mode: 'switch' | 'search') {
  if (mode === 'switch' && !selection.workspaces.value.length) return follow('/')
  panel.value = mode
  void dialog.value?.open(mode)
}

async function follow(to: string) {
  if (to === route.path) closeMenu()
  else await navigateTo(to)
}

useEventListener('keydown', (event) => {
  if (event.defaultPrevented || event.isComposing || event.altKey || event.repeat) return
  if (!(event.key === '/' || ((event.ctrlKey || event.metaKey) && event.key.toLowerCase() === 'k'))) return
  const target = event.target as HTMLElement
  if (target.isContentEditable || target.closest?.('input, textarea, select') || document.querySelector('dialog[open], [aria-modal="true"]')) return
  event.preventDefault()
  openPanel('search')
})
</script>

<template>
  <div class="app-frame" :class="{ 'nav-folded': !mobile && collapsed, 'nav-drawer': menuOpen }"
    :data-studio-theme="dark ? 'dark' : 'light'" @keydown.esc="closeMenu">
    <a class="skip-link" href="#main-content" :inert="menuOpen">Skip to main content</a>
    <header class="studio-bar studio-surface" :inert="menuOpen" :aria-hidden="menuOpen || undefined">
      <button ref="menuButton" class="nav-tool nav-outline" type="button" :aria-expanded="visible" aria-controls="primary-sidebar"
        :aria-label="mobile ? 'Menu' : 'Expand sidebar'" :title="mobile ? 'Menu' : 'Expand sidebar'" @click="toggleMenu">
        <StudioIcon name="panel" />
      </button>
      <StudioBrand />
      <button type="button" class="nav-tool" aria-label="Search navigation" @click="openPanel('search')"><StudioIcon name="search" /></button>
    </header>

    <aside v-show="visible" id="primary-sidebar" ref="sidebar" class="studio-sidebar studio-surface" aria-label="Workbench navigation"
      :inert="!visible" @click="dismissCurrentLink">
      <header class="studio-header">
        <StudioBrand />
        <button type="button" class="nav-tool nav-search" aria-label="Search navigation" aria-haspopup="dialog"
          title="Search navigation (/)" :aria-expanded="panel === 'search'" @click="openPanel('search')">
          <StudioIcon name="search" />
        </button>
        <button type="button" class="nav-tool nav-outline nav-fold" :aria-label="mobile ? 'Close navigation' : 'Collapse sidebar'"
          :title="mobile ? 'Close navigation' : 'Collapse sidebar'" @click="toggleMenu">
          <StudioIcon :name="mobile ? 'close' : 'panel'" :size="17" />
        </button>
      </header>

      <button class="studio-switch" type="button" :aria-haspopup="selection.workspaces.value.length ? 'dialog' : undefined"
        :aria-expanded="panel === 'switch'" :title="workspace?.root"
        :aria-label="workspace ? 'Switch workspace, ' + workspace.name : selection.workspaces.value.length ? 'Choose workspace' : 'Open workspace list'"
        @click="openPanel('switch')">
        <span class="studio-cover" :data-cover="cover" aria-hidden="true" />
        <span class="studio-workspace">
          <span class="studio-pair">
            <b>{{ workspace?.name || (selection.workspaces.value.length ? 'Choose workspace' : 'No workspace selected') }}</b>
            <small>{{ workspace?.root || (selection.workspaces.value.length ? 'View registered workspaces' : 'Open workspaces') }}</small>
          </span>
          <StudioIcon :name="selection.workspaces.value.length ? 'updown' : 'right'" :size="17" />
        </span>
      </button>

      <div class="studio-scroll">
        <nav v-if="scope.length" class="studio-scope" aria-label="Active workspace">
          <template v-for="item in scope" :key="item.to">
            <div class="studio-row" :class="{ 'tree-parent': item.icon === 'sites',
              'tree-current': item.icon === 'sites' && route.params.siteId && !treeOpen }">
              <NuxtLink class="studio-link" :to="item.to" @click="item.icon === 'sites' && (treeOpen = true)">
                <StudioIcon :name="item.icon" />{{ item.label }}
                <span v-if="item.count !== undefined" class="studio-qty" aria-hidden="true">{{ item.count }}</span>
              </NuxtLink>
              <button v-if="item.icon === 'sites'" type="button" class="nav-tool nav-branch" :aria-expanded="treeOpen"
                aria-controls="studio-sites" :aria-label="treeOpen ? 'Hide sites' : 'Show sites'" @click="treeOpen = !treeOpen">
                <StudioIcon :name="treeOpen ? 'down' : 'right'" :size="15" />
              </button>
            </div>
            <div v-if="item.icon === 'sites'" v-show="treeOpen" id="studio-sites">
              <p v-if="inventoryError" class="nav-empty">Sites unavailable. <button type="button" @click="retry">Retry</button></p>
              <p v-else-if="!inventory" class="nav-empty">Loading sites…</p>
              <p v-else-if="!sites.length" class="nav-empty">No sites in this workspace</p>
              <div v-for="site in sites" :key="site.to" class="studio-child">
                <NuxtLink :to="site.to" class="studio-site" :title="site.label">
                  <SiteMark :index="site.mark" /><span class="studio-site__name">{{ site.label }}</span>
                  <span v-if="site.status === 'Running'" class="studio-port">
                    <i /><span class="sr-only">{{ site.port ? 'Running on port' : 'Running' }}</span>{{ site.port ? ':' + site.port : '' }}
                  </span>
                  <span v-else class="sr-only">{{ site.status }}</span>
                </NuxtLink>
              </div>
            </div>
          </template>
        </nav>

        <nav class="studio-general" aria-label="Primary navigation">
          <NuxtLink v-for="item in pages" :key="item.to" :to="item.to" class="studio-link">
            <StudioIcon :name="item.icon" />{{ item.label }}
          </NuxtLink>
        </nav>
      </div>

      <SidebarActivity v-if="bootstrap.isLocal.value" :activity="activity" :workspace-id="id" :unavailable="unavailable" @retry="retry" />
      <footer class="studio-footer">
        <span class="studio-terminal" aria-hidden="true"><StudioIcon name="terminal" :size="21" /><i :class="{ offline: !connected }" /></span>
        <span class="studio-pair"><b>{{ serverName }}</b><small>{{ origin }}</small></span>
        <button type="button" class="nav-tool" :aria-label="dark ? 'Use light sidebar' : 'Use dark sidebar'"
          :title="dark ? 'Use light sidebar' : 'Use dark sidebar'" @click="dark = !dark">
          <StudioIcon :name="dark ? 'sun' : 'moon'" :size="16" />
        </button>
        <NuxtLink v-if="bootstrap.isLocal.value" to="/settings" class="nav-tool nav-outline" title="Settings" aria-label="Settings">
          <StudioIcon name="settings" />
        </NuxtLink>
      </footer>
    </aside>
    <div v-if="menuOpen" class="studio-scrim" aria-hidden="true" @click="closeMenu" />
    <NavigationDialog ref="dialog" :pages="searchable" :sites="sites" @follow="follow" @close="panel = undefined" />

    <main id="main-content" class="main-canvas" tabindex="-1" :inert="menuOpen" :aria-hidden="menuOpen || undefined">
      <slot />
    </main>
  </div>
</template>
