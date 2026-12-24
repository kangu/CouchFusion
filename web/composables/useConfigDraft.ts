import { computed, reactive, watch } from 'vue'
import type { CodingProvider, ConfigSource, EffectiveConfig, SiteRuntime, WorkspaceConfigEdit } from '../types/api'
import { branchError, isAbsolutePath, moduleNameError, remoteError, starterLabels, type Section, type SettingValue, type StarterKey } from '../utils/configuration'

export interface Setting<T extends SettingValue = SettingValue> {
  path: string
  label: string
  section: Section
  original: T | undefined
  inherited: T | undefined
  previousSource: ConfigSource | undefined
  inheritedSource: ConfigSource | undefined
  source: ConfigSource | undefined
  value: T
  changed: boolean
  canUndo: boolean
  resetting: boolean
  canReset: boolean
  error: string
  reset(): void
  undo(): void
}

export function useConfigDraft(read: () => EffectiveConfig) {
  // A missing entry leaves the file alone. Null explicitly removes the key.
  // Empty arrays, empty strings and false are ordinary override values.
  const edits = reactive(new Map<string, SettingValue | null>())
  const additions = reactive(new Set<string>())
  function discard() {
    edits.clear()
    additions.clear()
  }
  watch(read, discard)

  const model = computed(() => {
    const { config, sources, inherited, scope = 'workspace' } = read()
    const fields: Setting[] = []
    function field<T extends SettingValue>(
      section: Section, path: string, label: string, original: T, parent?: T,
      validate?: (value: T) => string, added = false, initial?: T,
    ): Setting<T> {
      const proposed = edits.get(path)
      const resetting = proposed === null
      const changed = proposed !== undefined
      const previousSource = added ? undefined : sources[path] ?? 'embedded'
      const inheritedSource = inherited?.sources[path]
      const current = (resetting ? parent ?? original : proposed ?? original) as T
      const setting: Setting<T> = {
        section, path, label, original: added ? undefined : original, inherited: parent,
        previousSource, inheritedSource,
        source: resetting ? inheritedSource : changed ? scope : previousSource,
        changed, resetting, canReset: parent !== undefined && previousSource === scope,
        canUndo: changed && (initial === undefined || current !== initial),
        error: changed && !resetting && validate ? validate(current) : '',
        get value() { return current },
        set value(next: T) {
          if (!added && JSON.stringify(next) === JSON.stringify(original)) edits.delete(path)
          else edits.set(path, next)
        },
        reset() { edits.set(path, null) },
        undo() {
          if (initial !== undefined) edits.set(path, initial)
          else edits.delete(path)
        },
      }
      fields.push(setting)
      return setting
    }

    const parent = inherited?.config
    const tool = scope === 'global' && config.agent
      ? field<CodingProvider>('general', 'agent.provider', 'Component coding tool', config.agent.provider, parent?.agent?.provider)
      : undefined
    const root = field('general', 'workspace.defaultRoot', 'Default project root',
      config.workspace.defaultRoot, parent?.workspace.defaultRoot,
      value => value === '.' || isAbsolutePath(value) ? '' : 'Enter an absolute path or a single dot for the current directory.')
    const runtime = field<SiteRuntime>('general', 'workspace.runtime', 'Runtime for new sites',
      config.workspace.runtime ?? 'bun', parent?.workspace.runtime)
    const starters = (Object.keys(starterLabels) as StarterKey[]).flatMap((key) => {
      const repo = config.repos[key]
      if (!repo) return []
      const base = parent?.repos[key]
      const prefix = `repos.${key}.`
      return [{
        key,
        url: field(key, prefix + 'url', 'Repository URL', repo.url, base?.url, remoteError),
        branch: field(key, prefix + 'branch', 'Branch', repo.branch, base?.branch, branchError),
        protocol: field(key, prefix + 'protocol', 'Protocol', repo.protocol, base?.protocol),
        auth: field(key, prefix + 'authPrompt', 'Prompt in the terminal', repo.authPrompt, base?.authPrompt),
      }]
    })

    const names = [...additions, ...Object.keys(config.modules).sort()]
    const modules = names.map((name) => {
      const path = `modules.${name}`
      const added = additions.has(name)
      const original = added ? undefined : config.modules[name]
      const base = parent && Object.hasOwn(parent.modules, name) ? parent.modules[name] : undefined
      // Older files can contain names the editor's dot-separated reset
      // paths cannot represent. Keep their exact IDs for default selection.
      const readOnly = Boolean(moduleNameError(name, []))
      const removed = !readOnly && edits.get(path) === null
      const removable = !readOnly && !base && Boolean(inherited)
      if (removed) {
        field('modules', path, name, name)
      }
      const description = field('modules', path + '.description', `${name} description`,
        original?.description ?? '', base?.description, undefined, added)
      const extend = field('modules', path + '.extends', `${name} extends`,
        original?.extends ?? '', base?.extends, value => /[\u0000-\u001f\u007f]/.test(value) ? 'Use a single line.' : '', added,
        added ? `@layers/${name}` : undefined)
      return { name, description, extend, added, removable, removed, path, readOnly }
    })
    const selection = field('defaults', 'prompts.defaultLayerSelection', 'Default modules',
      config.prompts.defaultLayerSelection, parent?.prompts.defaultLayerSelection)
    if (modules.some(item => item.removed && selection.value.includes(item.name))) {
      selection.error = 'Restore the removed module or change the default selection.'
    }
    const active = fields.filter(entry => !hiddenByRemoval(entry.path))
    const changes = active.filter(entry => entry.changed)
    const errors = active.filter(entry => entry.error)
    return { root, runtime, tool, starters, modules, selection, changes, errors }
  })

  function addModule(name: string) {
    additions.add(name)
    edits.set(`modules.${name}.extends`, `@layers/${name}`)
  }

  function removeModule(name: string) {
    if (moduleNameError(name, [])) return
    const path = `modules.${name}`
    if (additions.delete(name)) {
      edits.delete(path + '.description')
      edits.delete(path + '.extends')
    } else {
      edits.set(path, null)
    }
  }

  // Keep the draft in memory for Undo, but never mix a module reset and
  // modifications to its child fields in the same review or request.
  function hiddenByRemoval(path: string) {
    return path.startsWith('modules.') && edits.get(path.slice(0, path.lastIndexOf('.'))) === null
  }

  function edit(): WorkspaceConfigEdit {
    const result: WorkspaceConfigEdit = {}
    const revision = read().revision
    if (revision) result.revision = revision
    for (const [path, value] of edits) {
      if (hiddenByRemoval(path)) continue
      if (value === null) {
        (result.reset ??= []).push(path)
      } else if (path === 'agent.provider') {
        result.agent = { provider: value as CodingProvider }
      } else if (path === 'workspace.defaultRoot') {
        result.workspace = { ...result.workspace, defaultRoot: value as string }
      } else if (path === 'workspace.runtime') {
        result.workspace = { ...result.workspace, runtime: value as SiteRuntime }
      } else if (path === 'prompts.defaultLayerSelection') {
        result.prompts = { defaultLayerSelection: [...value as string[]] }
      } else {
        const parts = path.split('.')
        if (parts.length !== 3) throw new Error('Unsupported settings path.')
        const [group, key, field] = parts as [string, string, string]
        const section = group === 'repos' ? (result.repos ??= {}) : (result.modules ??= {})
        const current = Object.hasOwn(section, key) ? section[key] : {}
        section[key] = { ...current, [field]: value }
      }
    }
    return result
  }

  return { model, edit, discard, addModule, removeModule, restoreModule: (name: string) => edits.delete(`modules.${name}`) }
}
