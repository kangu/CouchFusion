export default defineNuxtRouteMiddleware(async (to) => {
  const workspaceId = String(to.params.workspaceId || '')
  if (!workspaceId) return navigateTo('/')
  const selection = useWorkspace()
  // Onboarding and other tabs can register a workspace after the shell
  // first loaded its inventory. Recheck an unknown ID before redirecting.
  if (!selection.ready.value || !selection.workspaces.value.some(({ id }) => id === workspaceId)) {
    try {
      await selection.validate()
    } catch {
      // Settings can show the session error and offer a retry in place.
      if (to.name === 'workspaces-workspaceId-config') return
      return navigateTo('/')
    }
  }
  if (!selection.workspaces.value.some(({ id }) => id === workspaceId)) return navigateTo('/')
})
