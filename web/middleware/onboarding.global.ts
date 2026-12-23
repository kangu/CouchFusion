export default defineNuxtRouteMiddleware(async (to) => {
  // Auto-open on initial launch. Explicit destinations stay reachable from
  // the sidebar while a journey is in progress.
  const firstNavigation = useState('first-navigation', () => true)
  if (!firstNavigation.value) return
  firstNavigation.value = false
  if (to.path !== '/') return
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
