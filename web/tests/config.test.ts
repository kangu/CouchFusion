import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import ConfigEditor from '../components/config/ConfigEditor.vue'
import type { AgentReadiness, EffectiveConfig } from '../types/api'

const effective: EffectiveConfig = {
  config: { workspace: { defaultRoot: '/apps' }, prompts: { defaultLayerSelection: ['content'] }, repos: {}, modules: {} },
  sources: { 'workspace.defaultRoot': 'global' },
}

function settings(scope: 'workspace' | 'global' = 'workspace'): EffectiveConfig {
  const starter = { url: 'https://repo.test/starter.git', branch: 'main', protocol: 'https', authPrompt: false }
  const config = {
    workspace: { defaultRoot: '/My Sites' },
    prompts: { defaultLayerSelection: ['content'] },
    repos: { init: { ...starter }, new: { ...starter }, create_layer: { ...starter } },
    modules: { content: { description: 'Content management', extends: '@layers/content' } },
  }
  const lower = scope === 'global' ? 'embedded' : 'global'
  return {
    scope,
    target: scope === 'global' ? '/home/me/.couchfusion/config.yaml' : '/srv/shop/couchfusion.yaml',
    revision: 'v1',
    config: { ...config, repos: { ...config.repos, new: { ...starter, branch: 'staging', authPrompt: true } } },
    sources: { 'repos.new.branch': scope, 'repos.new.authPrompt': scope, 'workspace.defaultRoot': lower },
    inherited: { config, sources: { 'repos.new.branch': lower, 'repos.new.authPrompt': lower } },
  }
}

describe('configuration flow', () => {
  it('defaults to Bun and saves a Node choice together with the project root', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective: settings('global') } })
    expect(wrapper.get<HTMLInputElement>('[name=runtime][value=bun]').element.checked).toBe(true)
    await wrapper.get('[name=runtime][value=node]').setValue(true)
    await wrapper.get('[name=defaultRoot]').setValue('/workspace')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('Node.js with npm')
    await wrapper.get('[data-test=confirm-config]').trigger('click')
    expect(wrapper.emitted('save')?.[0]).toEqual([{ revision: 'v1', workspace: { runtime: 'node', defaultRoot: '/workspace' } }])
  })

  it('keeps unsupported module IDs separate from editable dotted field paths', async () => {
    const data = settings('global')
    data.config.modules.search = { description: 'Original', extends: '@layers/search' }
    data.config.modules['search.description'] = { description: 'Other', extends: '@layers/search.description' }
    const wrapper = mount(ConfigEditor, { props: { effective: data } })
    await wrapper.get('[data-section=modules]').trigger('click')
    const row = wrapper.findAll('.module-entry').find(entry => entry.get('strong').text() === 'search.description')!
    await row.get('button').trigger('click')
    expect(row.find('input,textarea,[data-reset]').exists()).toBe(false)
    expect(row.text()).toContain('Read only')
    expect(row.text()).toContain('@layers/search.description')
    const valid = wrapper.findAll('.module-entry').find(entry => entry.get('strong').text() === 'search')!
    await valid.get('button').trigger('click')
    await valid.get('[name="modules.search.description"]').setValue('Updated')
    await wrapper.get('form').trigger('submit')
    await wrapper.get('[data-test=confirm-config]').trigger('click')
    expect(wrapper.emitted('save')?.[0]).toEqual([{ revision: 'v1', modules: { search: { description: 'Updated' } } }])
  })

  it('allows setup without a provider and never exposes provider selection in workspace files', async () => {
    const data = settings('global')
    data.config.agent = { provider: 'off' }
    const check = vi.fn()
    const wrapper = mount(ConfigEditor, { props: { effective: data, setupMode: true, check } })
    expect(wrapper.get<HTMLInputElement>('[value=off]').element.checked).toBe(true)
    await wrapper.get('[data-test=continue-settings]').trigger('click')
    expect(wrapper.emitted('continue')).toHaveLength(1)
    expect(check).not.toHaveBeenCalled()
    await wrapper.setProps({ effective: { ...data, scope: 'workspace' } })
    expect(wrapper.find('[value=claude]').exists()).toBe(false)
  })

  it('checks a local login before saving a provider without submitting account information', async () => {
    const data = settings('global')
    data.config.agent = { provider: 'off' }
    const check = vi.fn().mockResolvedValueOnce({ provider: 'claude', status: 'unauthenticated', available: false })
      .mockResolvedValueOnce({ provider: 'claude', status: 'ready', available: true, version: '2.1.355', accountType: 'claude.ai' })
    const wrapper = mount(ConfigEditor, { props: { effective: data, setupMode: true, check } })
    await wrapper.get('[value=claude]').setValue(true)
    await wrapper.get('[data-test=check-tool]').trigger('click')
    await flushPromises()
    expect(check).toHaveBeenCalledWith('claude')
    expect(wrapper.text()).toContain('claude auth login')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.find('[data-test=confirm-config]').exists()).toBe(false)
    await wrapper.get('[data-test=check-tool]').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toContain('2.1.355')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('Claude Code')
    await wrapper.get('[data-test=confirm-config]').trigger('click')
    expect(wrapper.emitted('save')?.[0]).toEqual([{ revision: 'v1', agent: { provider: 'claude' } }])
  })

  it('does not apply an old connection result to another selection', async () => {
    const data = settings('global')
    data.config.agent = { provider: 'off' }
    let done!: (value: AgentReadiness) => void
    const check = vi.fn(() => new Promise<AgentReadiness>(resolve => { done = resolve }))
    const wrapper = mount(ConfigEditor, { props: { effective: data, check } })
    await wrapper.get('[value=claude]').setValue(true)
    await wrapper.get('[data-test=check-tool]').trigger('click')
    await wrapper.get('[value=codex]').setValue(true)
    done({ provider: 'claude', available: true, status: 'ready', version: '2.1.355' })
    await flushPromises()
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).not.toContain('2.1.355')
    expect(wrapper.find('[data-test=confirm-config]').exists()).toBe(false)
  })

  it.each(['.', '/My sites', 'D:\\My sites\\Demo', 'C:/Projects and Sites', '\\\\server\\team share\\apps'])('accepts a project root of %s', async (value) => {
    const wrapper = mount(ConfigEditor, { props: { effective: settings('global') } })
    await wrapper.get('[name=defaultRoot]').setValue(value)
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('/home/me/.couchfusion/config.yaml')
    await wrapper.get('[data-test=confirm-config]').trigger('click')
    expect(wrapper.emitted('save')?.[0]).toEqual([{ revision: 'v1', workspace: { defaultRoot: value } }])
  })

  it('keeps edits across sections and reviews only changed fields, including false and resets', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective: settings() } })
    const section = (name: string) => wrapper.get(`[data-section="${name}"]`).trigger('click')
    await section('new')
    await wrapper.get('[data-reset="repos.new.branch"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>('[name="repos.new.branch"]').element.value).toBe('main')
    await wrapper.get('[name="repos.new.authPrompt"]').setValue(false)
    await section('init')
    await wrapper.get('[name="repos.init.protocol"]').setValue('ssh')
    await wrapper.get('[name="repos.init.url"]').setValue('git@repo.test:org/base.git')
    await section('create_layer')
    await wrapper.get('[name="repos.create_layer.branch"]').setValue('feature/layers')
    await section('defaults')
    await wrapper.get('[value="content"]').setValue(false)
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('staging')
    expect(wrapper.text()).toContain('main')
    expect(wrapper.text()).toContain('No modules')
    expect(wrapper.text()).toContain('/srv/shop/couchfusion.yaml')
    expect(wrapper.get('pre').text()).toContain('authPrompt: false')
    expect(wrapper.get('pre').text()).not.toContain('revision')
    expect(wrapper.get('pre').text()).not.toContain('defaultRoot')
    expect(wrapper.emitted('save')).toBeUndefined()
    await wrapper.get('[data-test=confirm-config]').trigger('click')
    expect(wrapper.emitted('save')?.[0]).toEqual([{
      revision: 'v1', reset: ['repos.new.branch'],
      repos: { init: { protocol: 'ssh', url: 'git@repo.test:org/base.git' }, new: { authPrompt: false }, create_layer: { branch: 'feature/layers' } },
      prompts: { defaultLayerSelection: [] },
    }])
  })

  it('adds a custom module and selects it before the first save', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective: settings('global') } })
    await wrapper.get('[data-section=modules]').trigger('click')
    await wrapper.get('[name=moduleName]').setValue('content')
    expect(wrapper.get('[data-test=add-module]').attributes('disabled')).toBeDefined()
    await wrapper.get('[name=moduleName]').setValue('../search')
    expect(wrapper.get('[data-test=add-module]').attributes('disabled')).toBeDefined()
    await wrapper.get('[name=moduleName]').setValue('search')
    await wrapper.get('[data-test=add-module]').trigger('click')
    await wrapper.get('[name="modules.search.description"]').setValue('Site search')
    await wrapper.get('[name="modules.search.extends"]').setValue('@local/search')
    await wrapper.get('[data-section=defaults]').trigger('click')
    await wrapper.get('[value=search]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await wrapper.get('[data-test=confirm-config]').trigger('click')
    expect(wrapper.emitted('save')?.[0]).toEqual([{
      revision: 'v1', modules: { search: { description: 'Site search', extends: '@local/search' } },
      prompts: { defaultLayerSelection: ['content', 'search'] },
    }])
  })

  it('keeps new module defaults when an edit is undone', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective: settings('global') } })
    await wrapper.get('[data-section=modules]').trigger('click')
    await wrapper.get('[name=moduleName]').setValue('search')
    await wrapper.get('[data-test=add-module]').trigger('click')
    await wrapper.get('[name="modules.search.extends"]').setValue('@local/search')
    await wrapper.get('[data-undo="modules.search.extends"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>('[name="modules.search.extends"]').element.value).toBe('@layers/search')
    expect(wrapper.find('[data-undo="modules.search.extends"]').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    await wrapper.get('[data-test=confirm-config]').trigger('click')
    expect(wrapper.emitted('save')?.[0]).toEqual([{
      revision: 'v1', modules: { search: { extends: '@layers/search' } },
    }])
  })

  it('can undo removing a local module without losing the draft or sending conflicting edits', async () => {
    const data = settings('global')
    data.config.modules = { ...data.config.modules, search: { description: 'Original', extends: '@layers/search' } }
    const wrapper = mount(ConfigEditor, { props: { effective: data } })
    await wrapper.get('[data-section=modules]').trigger('click')
    await wrapper.findAll('.module-open').find(button => button.text().includes('search'))!.trigger('click')
    await wrapper.get('[name="modules.search.description"]').setValue('Updated description')
    await wrapper.get('.module-remove button').trigger('click')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).not.toContain('Updated description')
    await wrapper.get('[data-test=confirm-config]').trigger('click')
    expect(wrapper.emitted('save')?.[0]).toEqual([{ revision: 'v1', reset: ['modules.search'] }])
    await wrapper.get('form').trigger('keydown.esc')
    await wrapper.get('.module-remove button').trigger('click')
    expect(wrapper.get<HTMLTextAreaElement>('[name="modules.search.description"]').element.value).toBe('Updated description')
  })

  it('prevents review of empty, invalid or credential-bearing edits even in other sections', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective: settings() } })
    const submit = () => wrapper.get('form').trigger('submit')
    await submit()
    expect(wrapper.find('[data-test=confirm-config]').exists()).toBe(false)
    await wrapper.get('[data-section=new]').trigger('click')
    const url = wrapper.get('[name="repos.new.url"]')
    for (const value of ['not a url', 'https://user:fake-secret@repo.test/site', 'https://repo.test/site?token=fake-secret']) {
      await url.setValue(value)
      await submit()
      expect(wrapper.find('[data-test=confirm-config]').exists()).toBe(false)
      expect(wrapper.text()).not.toContain('fake-secret')
    }
    await url.setValue('https://repo.test/other')
    await wrapper.get('[name="repos.new.branch"]').setValue('bad..name')
    await wrapper.get('[data-section=general]').trigger('click')
    await submit()
    expect(wrapper.find('[data-test=confirm-config]').exists()).toBe(false)
    expect(wrapper.emitted('save')).toBeUndefined()
  })

  it('lets a user undo a reset and prevents stale review and duplicate saves', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective: settings('global') } })
    await wrapper.get('[data-section=new]').trigger('click')
    await wrapper.get('[data-reset="repos.new.branch"]').trigger('click')
    await wrapper.get('[data-undo="repos.new.branch"]').trigger('click')
    expect(wrapper.get<HTMLInputElement>('[name="repos.new.branch"]').element.value).toBe('staging')
    await wrapper.get('[name="repos.new.branch"]').setValue('release')
    await wrapper.get('form').trigger('submit')
    await wrapper.setProps({ stale: true })
    await wrapper.get('[data-test=confirm-config]').trigger('click')
    expect(wrapper.text()).toContain('release')
    expect(wrapper.emitted('save')).toBeUndefined()
  })

  it('shows layered provenance and requires review before save', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective } })

    expect(wrapper.text()).toContain('global')
    await wrapper.get('[name="defaultRoot"]').setValue('/projects')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('Review configuration')
    expect(wrapper.emitted('save')).toBeUndefined()
    await wrapper.get('[data-test="confirm-config"]').trigger('click')
    expect(wrapper.emitted('save')?.[0]).toEqual([{ workspace: { defaultRoot: '/projects' } }])
  })

  it('submits only the edited setting and the revision reviewed by the user', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective: { ...effective, revision: 'original' } } })
    await wrapper.get('[name="defaultRoot"]').setValue('/projects with spaces')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('/apps')
    expect(wrapper.text()).toContain('/projects with spaces')
    await wrapper.get('[data-test="confirm-config"]').trigger('click')
    expect(wrapper.emitted('save')).toEqual([[{
      workspace: { defaultRoot: '/projects with spaces' },
      revision: 'original',
    }]])
  })

  it('requires a new review after reloading even when the displayed setting stayed the same', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective: { ...effective, revision: 'original' } } })
    await wrapper.get('[name="defaultRoot"]').setValue('/proposed')
    await wrapper.get('form').trigger('submit')
    await wrapper.setProps({ effective: { ...effective, revision: 'updated' } })
    expect(wrapper.find('[data-test="confirm-config"]').exists()).toBe(false)
    expect(wrapper.get<HTMLInputElement>('[name="defaultRoot"]').element.value).toBe('/apps')
    expect(wrapper.emitted('save')).toBeUndefined()
  })

  it('blocks duplicate form submissions while saving', async () => {
    const wrapper = mount(ConfigEditor, { props: { effective } })
    await wrapper.get('form').trigger('submit')
    await wrapper.setProps({ saving: true })
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('save')).toBeUndefined()
  })
})
