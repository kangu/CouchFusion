export default defineNuxtRouteMiddleware(async (to) => {
  // Defaults are useful before the first workspace is connected.
  if (to.path === '/getting-started' || to.path === '/settings' || to.name === 'workspaces-workspaceId-config') return
  const onboarding = useOnboarding()
  const bootstrap = useBootstrap()
  try {
    await bootstrap.load()
    if (!bootstrap.isLocal.value) return
    await onboarding.load()
    if (onboarding.autoOpen.value) return navigateTo('/getting-started')
  } catch {
    // Onboarding must never make the existing workbench unavailable.
  }
})
