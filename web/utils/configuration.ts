import type { CodingProvider, ConfigSource, Site, SiteRuntime, WorkspaceConfigEdit } from '../types/api'

export const runtimeLabels: Record<SiteRuntime, string> = { bun: 'Bun', node: 'Node.js with npm' }

export function siteRuntimeLabel(site: Site) {
  return site.runtime ? runtimeLabels[site.runtime] : site.packageManager || runtimeLabels.bun
}

export const toolLabels: Record<CodingProvider, string> = { off: 'Off', codex: 'Codex', claude: 'Claude Code' }

export const starterLabels = {
  init: 'Workspace starter',
  new: 'Site starter',
  create_layer: 'Layer starter',
} as const

export type StarterKey = keyof typeof starterLabels
export type Section = 'general' | StarterKey | 'modules' | 'defaults'
export type SettingValue = string | boolean | string[]
export const sourceLabels: Record<ConfigSource, string> = {
  embedded: 'Built-in',
  global: 'Global',
  workspace: 'Workspace',
}

export function displayValue(value?: SettingValue, path?: string) {
  if (path === 'workspace.runtime' && typeof value === 'string') return runtimeLabels[value as SiteRuntime] || value
  if (path === 'agent.provider' && typeof value === 'string') return toolLabels[value as CodingProvider] || 'Off'
  if (Array.isArray(value)) return value.length ? value.join(', ') : 'No modules'
  if (typeof value === 'boolean') return value ? 'Enabled' : 'Disabled'
  return value === undefined ? 'Not set' : value || 'Empty'
}

export function isAbsolutePath(value: string) {
  if (value !== value.trim() || /[\u0000-\u001f\u007f]/.test(value)) return false
  return /^(?:\/|[a-z]:[\\/]|\\\\[^\\/]+[\\/][^\\/]+)/i.test(value)
}

export function branchError(value: string) {
  if (!value || value === 'HEAD' || value === '@' || /(^-|[ ~^:?*[\\\u0000-\u001f\u007f]|\.{2}|@{|\.$)/.test(value)
    || value.split('/').some(part => !part || part.startsWith('.') || part.endsWith('.lock'))) {
    return 'Enter a Git branch name, such as main or feature/search.'
  }
  return ''
}

// Keep the folder name in the review identical to the one created on disk.
export function projectNameError(value: string) {
  return /^[a-z0-9](?:[a-z0-9-]*[a-z0-9])?$/.test(value)
    ? '' : 'Use lowercase letters and numbers. Hyphens are allowed between them.'
}

export function remoteError(value: string) {
  const hint = 'Use an HTTPS, SSH or local repository path without credentials, a query or a fragment.'
  if (/[?#\u0000-\u001f\u007f]/.test(value)) return hint
  if (/^git@[a-z0-9][a-z0-9.-]*:\S+$/i.test(value) || isAbsolutePath(value)) return ''
  if (!/^(https|ssh|file):\/\//.test(value)) return hint
  try {
    const url = new URL(value)
    if (!url.pathname || url.pathname === '/' || url.password) return hint
    if (url.protocol === 'file:') return !url.host && url.pathname.startsWith('/') ? '' : hint
    if (!url.hostname || /\s/.test(value) || (url.username && !(url.protocol === 'ssh:' && url.username === 'git'))) return hint
    return ''
  } catch {
    return hint
  }
}

export function moduleNameError(name: string, names: string[]) {
  if (!/^[a-z0-9][a-z0-9_-]*$/i.test(name)) return 'Start with a letter or number. Use letters, numbers, hyphens or underscores.'
  if (names.includes(name)) return 'This module is already in the catalog.'
  return ''
}

// This is the submitted subset, never a serialization of the user's file.
// Keys come from the editor schema. YAML accepts JSON strings and flow lists.
export function previewYAML({ reset, revision: _revision, ...changes }: WorkspaceConfigEdit) {
  function lines(fields: object, indent = ''): string[] {
    return Object.entries(fields).flatMap(([key, value]) => {
      const label = /^[a-z][a-z0-9_-]*$/i.test(key) && !/^(?:true|false|null|yes|no|on|off)$/i.test(key) ? key : JSON.stringify(key)
      const prefix = `${indent}${label}:`
      return typeof value === 'object' && !Array.isArray(value)
        ? [prefix, ...lines(value, indent + '  ')]
        : [`${prefix} ${JSON.stringify(value)}`]
    })
  }
  return [...(reset ?? []).map(path => `# Remove ${path}`), ...lines(changes)].join('\n')
}
