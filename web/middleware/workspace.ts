export default defineNuxtRouteMiddleware(async (to) => {
  const workspaceId = String(to.params.workspaceId || '')
  if (!workspaceId) return navigateTo('/')
  const selection = useWorkspace()
  if (!selection.ready.value) {
    try {
      await selection.validate()
    } catch {
      // Settings can show the session error and offer a retry in place.
      if (to.name === 'workspaces-workspaceId-config') return
      return navigateTo('/')
    }
  }
  if (!selection.select(workspaceId)) return navigateTo('/')
})
