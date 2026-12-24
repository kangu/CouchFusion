import { flushPromises, mount } from '@vue/test-utils'
import { ref } from 'vue'
import { describe, expect, it, vi } from 'vitest'
import AgentHealthCard from '../components/system/AgentHealthCard.vue'
import HealthCard from '../components/system/HealthCard.vue'
import SystemPage from '../pages/system.vue'
import type { AgentReadiness } from '../types/api'

describe('agent health card', () => {
  it.each([
    [{ status: 'ready', available: true, version: '0.144.4', accountType: 'chatgpt' }, '0.144.4'],
    [{ status: 'missing', available: false }, 'codex --version'],
    [{ status: 'launch_failed', available: false, problem: 'Could not launch app-server' }, 'codex --version'],
    [{ status: 'unsupported', available: false, version: '0.100.0' }, 'supported Codex'],
    [{ status: 'unauthenticated', available: false }, 'codex login'],
    [{ status: 'restarting', available: false }, 'restarting'],
  ] as Array<[AgentReadiness, string]>)('renders safe read-only checks for %s', (readiness, expected) => {
    const wrapper = mount(AgentHealthCard, { props: { readiness } })
    expect(wrapper.text()).toContain(expected)
    expect(wrapper.text()).toContain('Codex binary')
    expect(wrapper.text()).toContain('App server')
    expect(wrapper.text()).toContain('Local account')
    expect(wrapper.text()).toContain('couchfusion-control')
    expect(wrapper.text()).toContain('Component skill')
    expect(wrapper.findAll('button')).toHaveLength(0)
    expect(wrapper.text()).not.toContain('Install Codex')
    expect(wrapper.text()).not.toContain('credential')
    expect(wrapper.text()).not.toContain('stderr')
  })

  it('is mounted by the system page beside read-only dependency checks', async () => {
    const available = { available: true, version: 'fixture' }
    vi.stubGlobal('useApi', () => ({
      get: vi.fn().mockResolvedValue({
        git: available, bun: available, node: available, couchdb: available,
        agent: { status: 'ready', available: true, version: '0.144.4', accountType: 'chatgpt' },
      }),
      post: vi.fn(),
    }))
    vi.stubGlobal('useWorkspace', () => ({
      ready: ref(true), activeWorkspaceId: ref('w1'), validate: vi.fn(),
    }))
    vi.stubGlobal('useActivityStore', () => ({ trackJob: vi.fn() }))
    vi.stubGlobal('useBootstrap', () => ({ isLocal: ref(true) }))

    const wrapper = mount(SystemPage)
    await flushPromises()

    expect(wrapper.findAll('.health-card')).toHaveLength(5)
    expect(wrapper.get('.agent-health-card').text()).toContain('Codex generation')
  })

  it.each([true, false])('offers no repairs on a managed or unverified control plane (managed = %s)', async (managed) => {
    const down = { available: false, problem: 'not installed', installMethod: 'apt' }
    vi.stubGlobal('useApi', () => ({
      get: vi.fn().mockResolvedValue({
        git: { available: true, version: 'git version 2.47' }, bun: down, node: down, couchdb: down,
        agent: { status: 'ready', available: true, version: 'codex-cli 0.144.4', accountType: 'model gpt-5.6-sol' },
      }),
      post: vi.fn(),
    }))
    vi.stubGlobal('useWorkspace', () => ({ ready: ref(true), activeWorkspaceId: ref('hydra1'), validate: vi.fn() }))
    vi.stubGlobal('useActivityStore', () => ({ trackJob: vi.fn() }))
    vi.stubGlobal('useBootstrap', () => ({ isLocal: ref(false), isManaged: ref(managed) }))

    const wrapper = mount(SystemPage)
    await flushPromises()

    if (managed) expect(wrapper.text()).toContain('not installed')
    expect(wrapper.text()).not.toContain('Set up')
    expect(wrapper.find('.agent-health-card').exists()).toBe(false)
  })
})

describe('dependency repairs', () => {
  it('can check and confirm Git locally before the first workspace, once per submit', async () => {
    const down = { available: false, problem: 'Install manually' }
    const get = vi.fn().mockResolvedValue({
      git: { available: false, installMethod: 'apt' }, bun: down, node: down, couchdb: down,
    })
    const post = vi.fn().mockResolvedValue({ id: 'j1' })
    const trackJob = vi.fn()
    vi.stubGlobal('useApi', () => ({ get, post }))
    vi.stubGlobal('useWorkspace', () => ({ ready: ref(true), activeWorkspaceId: ref('') }))
    vi.stubGlobal('useBootstrap', () => ({ isLocal: ref(true), isManaged: ref(false) }))
    vi.stubGlobal('useActivityStore', () => ({ trackJob }))
    vi.stubGlobal('navigateTo', vi.fn())
    const wrapper = mount(SystemPage, { attachTo: document.body })
    await flushPromises()
    expect(get).toHaveBeenCalledWith('/system/health')
    expect(wrapper.text()).toContain('node --version')
    expect(wrapper.findAll('.health-card button')).toHaveLength(1)
    await wrapper.get('.health-card button').trigger('click')
    expect(post).not.toHaveBeenCalled()
    expect(wrapper.get('.repair-confirm').text()).toContain('apt')
    expect(wrapper.find('input').exists()).toBe(false)
    await wrapper.get('.repair-confirm button').trigger('click')
    await flushPromises()
    expect(document.activeElement?.textContent).toContain('Set up Git')
    await wrapper.get('.health-card button').trigger('click')
    const confirm = wrapper.findAll('.repair-confirm button').at(-1)!
    await Promise.all([confirm.trigger('click'), confirm.trigger('click')])
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith('/system/dependencies/git/install')
    expect(trackJob).toHaveBeenCalledWith({ id: 'j1' })
    wrapper.unmount()
  })

  it('keeps recovery advice visible even if CouchDB started after an interrupted install', () => {
    const problem = 'Check ~/.couchfusion/couchdb.env.pending before continuing.'
    const wrapper = mount(HealthCard, {
      props: { name: 'CouchDB', component: 'couchdb', repairable: true, health: { available: true, problem } },
    })
    expect(wrapper.text()).toContain(problem)
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it.each([undefined, 'unknown', 'bun'])('fails closed for missing or incompatible repair methods (%s)', (method) => {
    const wrapper = mount(HealthCard, {
      props: { name: 'Git', component: 'git', repairable: true, health: { available: false, ...(method ? { installMethod: method } : {}) } },
    })
    expect(wrapper.find('button').exists()).toBe(false)
    expect(wrapper.text()).toContain('git --version')
  })
})
