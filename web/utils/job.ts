import type { JobSnapshot } from '../types/api'

const titles: Record<string, string> = {
  'site.create': 'Create site',
  'layer.create': 'Create layer',
  'workspace.initialize': 'Initialize workspace',
  'component-registry.rebuild': 'Rebuild component registry',
  'dependency.install.git': 'Install Git',
  'dependency.install.bun': 'Install Bun',
  'dependency.install.node': 'Install Node.js with npm',
  'dependency.install.couchdb': 'Install CouchDB',
}

export function runningJob(job: JobSnapshot) {
  return ['queued', 'running', 'stopping'].includes(job.status)
}

export function workspaceCreated(job: JobSnapshot) {
  return job.type === 'workspace.initialize' && job.events.some(event => event.code === 'workspace.init.completed')
}

export function editorSetupPending(job: JobSnapshot) {
  return job.type === 'site.create' && job.status === 'failed' && job.events.some(event => event.code === 'site.editor.incomplete')
}

export function shouldRefreshComponents(job: JobSnapshot, workspaceId?: string, siteId?: string) {
  if (!workspaceId || !siteId || job.workspaceId !== workspaceId || job.siteId !== siteId) return false
  // The starter's postinstall script builds the registry, including on the first install.
  return job.type === 'task.run' && job.status === 'succeeded'
    && (job.taskId === 'install' || job.taskId === 'script:postinstall' || job.taskId === 'script:registry:build')
}

export function jobSummary(job: JobSnapshot, workspaceName?: string) {
  const running = runningJob(job)
  const success = job.status === 'succeeded'
  const cancelled = job.status === 'cancelled'
  const editorPending = editorSetupPending(job)
  const partial = !success && !running && (workspaceCreated(job) || job.events.some(event =>
    ['provision.partial', 'site.create.completed', 'layer.create.completed'].includes(event.code)))
  const title = job.type === 'task.run' ? (job.taskId?.replace(/^script:/, '') || 'Site task') : titles[job.type] || job.type
  const context = job.type === 'workspace.initialize' ? job.workspaceId : workspaceName || job.workspaceId
  const target = [context, job.siteId || job.layerId].filter(Boolean).join(' · ')
  const status = running ? (job.status === 'stopping' ? 'Stopping' : job.status === 'queued' ? 'Queued' : 'Running')
    : success ? 'Completed' : cancelled ? 'Cancelled' : editorPending ? 'Editor setup pending' : partial ? 'Partially created' : 'Failed'
  let guidance = ''
  let link: { to: string; label: string } | undefined
  const workspace = job.workspaceId ? `/workspaces/${encodeURIComponent(job.workspaceId)}` : ''
  if (running) {
    guidance = job.status === 'stopping' && job.type.startsWith('dependency.install.')
      ? 'Waiting for the current package command to finish safely. Run checks before retrying.'
      : 'You can leave this page and check progress in Activity.'
  } else if (job.type.startsWith('dependency.install.')) {
    guidance = success ? 'Check that the tool is available before continuing.' : 'Run checks again to see what still needs setup.'
    if (!success && job.type === 'dependency.install.couchdb') {
      guidance = 'Check the service before retrying. If setup saved a private login, look in ~/.couchfusion/couchdb.env.pending.'
    }
    link = { to: '/system', label: 'Check system' }
  } else if (job.type === 'workspace.initialize') {
    guidance = success ? 'Select the workspace to continue.'
      : workspaceCreated(job) ? 'Files were created. Check the workspace list before registering this exact path.'
      : partial ? 'Inspect the layers folder before choosing a new path or registering existing files.'
      : 'Check the destination and starter branch before trying again.'
    link = { to: '/', label: 'View workspaces' }
  } else if (job.type === 'layer.create') {
    guidance = success ? 'Check the layer in your workspace.'
      : partial ? 'Inspect the files left in layers before choosing a new name.' : 'Check the layer name and starter branch before trying again.'
    if (workspace) link = { to: workspace + '/layers', label: 'View layers' }
  } else if (editorPending && job.siteId) {
    guidance = 'Your site is ready. Choose Set up editor under Operations to verify the account or try again.'
    if (workspace) link = { to: workspace + '/sites/' + encodeURIComponent(job.siteId), label: 'Open site workbench' }
  } else if (job.siteId) {
    const newSite = job.type === 'site.create'
    if (newSite) {
      guidance = success ? 'Install dependencies to run locally.'
        : partial ? 'Inspect the files left in apps before choosing a new name.' : 'Check the site settings before trying again.'
    } else {
      guidance = success ? 'Return to the site to continue.' : 'Review the output before running the task again.'
    }
    if (workspace) link = newSite && !success
      ? { to: workspace + '/sites', label: 'View sites' }
      : { to: workspace + '/sites/' + encodeURIComponent(job.siteId), label: 'Open site' }
  } else {
    guidance = success ? 'Review the final output.' : 'Review the output before trying again.'
  }
  return { title, status, target, guidance, link, running, editorPending }
}
