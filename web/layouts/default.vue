<script setup lang="ts">
const route = useRoute()
const { activeWorkspaceId } = useWorkspace()
const menuOpen = ref(false)
const menuButton = ref<HTMLButtonElement>()
const sidebar = ref<HTMLElement>()
const narrow = useMediaQuery('(max-width: 880px)')
const onboarding = useOnboarding()
const bootstrap = useBootstrap()

watch(bootstrap.isLocal, (local) => {
  if (local) void onboarding.load().catch(() => undefined)
}, { immediate: true })

watch([() => route.fullPath, narrow], () => {
  menuOpen.value = false
})

function closeMenu() {
  if (!menuOpen.value) return
  menuOpen.value = false
  menuButton.value?.focus()
}

async function toggleMenu() {
  if (menuOpen.value) return closeMenu()
  menuOpen.value = true
  await nextTick()
  sidebar.value?.querySelector<HTMLAnchorElement>('.primary-nav__link')?.focus()
}

const primaryNavigation = computed(() => [
  ...(bootstrap.isLocal.value ? [{ label: onboarding.state.value?.status === 'paused' ? 'Resume setup' : 'Getting started', to: '/getting-started', index: '01' }] : []),
  { label: 'Workspaces', to: '/', index: '02' },
  { label: 'Activity', to: '/activity', index: '03' },
  { label: 'System', to: '/system', index: '04' },
  ...(bootstrap.isLocal.value ? [{ label: 'Settings', to: '/settings', index: '05' }] : []),
  // Rust control plane only (phase 2): read-only systemd units on the server.
  ...(bootstrap.has('services') ? [{ label: 'Services', to: '/services', index: '05' }] : []),
])

const workspaceNavigation = computed(() => activeWorkspaceId.value ? [
  { label: 'Overview', to: `/workspaces/${activeWorkspaceId.value}` },
  { label: 'Sites', to: `/workspaces/${activeWorkspaceId.value}/sites` },
  { label: 'Layers', to: `/workspaces/${activeWorkspaceId.value}/layers` },
  ...(bootstrap.isLocal.value ? [{ label: 'Configuration', to: `/workspaces/${activeWorkspaceId.value}/config` }] : []),
] : [])
</script>

<template>
  <div class="app-frame" @keydown.esc="closeMenu">
    <a class="skip-link" href="#main-content">Skip to main content</a>

    <header class="mobile-bar">
      <NuxtLink class="brand brand--mobile" to="/" aria-label="CouchFusion home">
        <span class="brand__mark" aria-hidden="true"><i /><i /><i /></span>
        <span>CouchFusion</span>
      </NuxtLink>
      <button ref="menuButton" class="menu-toggle" type="button" :aria-expanded="menuOpen" aria-controls="primary-sidebar" @click="toggleMenu">
        <span>{{ menuOpen ? 'Close' : 'Menu' }}</span>
        <b aria-hidden="true" />
      </button>
    </header>

    <aside id="primary-sidebar" ref="sidebar" class="sidebar" :class="{ 'sidebar--open': menuOpen }" :inert="narrow && !menuOpen">
      <div class="sidebar__grain" aria-hidden="true" />
      <NuxtLink class="brand" to="/" aria-label="CouchFusion home">
        <span class="brand__mark" aria-hidden="true"><i /><i /><i /></span>
        <span class="brand__copy"><strong>CouchFusion</strong><small>Local workbench</small></span>
      </NuxtLink>

      <nav class="primary-nav" aria-label="Primary navigation">
        <NuxtLink v-for="item in primaryNavigation" :key="item.to" :to="item.to" class="primary-nav__link">
          <span aria-hidden="true">{{ item.index }}</span>
          <strong>{{ item.label }}</strong>
        </NuxtLink>
      </nav>

      <section v-if="workspaceNavigation.length" class="workspace-nav" aria-labelledby="workspace-nav-title">
        <p id="workspace-nav-title" class="eyebrow">Active workspace</p>
        <nav aria-label="Active workspace">
          <NuxtLink v-for="item in workspaceNavigation" :key="item.to" :to="item.to">{{ item.label }}</NuxtLink>
        </nav>
      </section>

      <div class="sidebar__status">
        <span class="signal" aria-hidden="true" />
        <div><strong>Local channel</strong><small>Loopback secured</small></div>
      </div>
    </aside>

    <button v-if="menuOpen" class="sidebar-scrim" type="button" aria-label="Close navigation" @click="closeMenu" />

    <main id="main-content" class="main-canvas" tabindex="-1" :inert="menuOpen">
      <div class="main-canvas__coordinate" aria-hidden="true">CF / 127.0.0.1</div>
      <slot />
    </main>
  </div>
</template>
