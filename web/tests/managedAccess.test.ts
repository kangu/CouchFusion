import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import DevPage from '../pages/workspaces/[workspaceId]/dev/[siteId].vue'
import { createBootstrap } from '../composables/useBootstrap'
import { createApiSession } from '../composables/useApi'

afterEach(() => {
  vi.unstubAllGlobals()
})

async function openDev(info: unknown) {
  const session = createApiSession()
  const bootstrap = createBootstrap({ get: vi.fn().mockResolvedValue(info) }, session)
  await bootstrap.load()
  const get = vi.fn(async (path: string) => path.endsWith('/dev')
    ? { siteId: 'demo', status: 'stopped', url: 'http://localhost:9181' } : [])
  const close = vi.fn()
  vi.stubGlobal('EventSource', class { close = close; addEventListener() {} })
  vi.stubGlobal('definePageMeta', vi.fn())
  vi.stubGlobal('useRoute', () => ({ params: { workspaceId: 'w1', siteId: 'demo' }, query: {} }))
  vi.stubGlobal('useApi', () => ({ get }))
  vi.stubGlobal('useBootstrap', () => bootstrap)
  const wrapper = mount(DevPage, { global: { stubs: {
    NuxtLink: true, DevAgentDrawer: true, DevComponentsDrawer: true, DevGitDrawer: true, DevDeleteModal: true,
    DevLogsDrawer: true, DevRequestDrawer: true, DevSourceViewer: true,
  } } })
  await flushPromises()
  return { wrapper, get, session, close }
}

describe('direct dev page access', () => {
  it.each([
    { version: '1' },
    { version: '1', mode: 'managed', backend: 'go', capabilities: ['services'] },
    { version: '1', mode: 'unknown', capabilities: ['dev-sessions'] },
  ])('does not open a session or offer dev controls without a verified capability %j', async (info) => {
    const { wrapper, get } = await openDev(info)
    expect(get).not.toHaveBeenCalled()
    expect(wrapper.find('button').exists()).toBe(false)
    expect(wrapper.text()).toContain('Dev sessions')
    wrapper.unmount()
  })

  it('only uses advertised operations and disconnects on session loss', async () => {
    const { wrapper, get, session, close } = await openDev({ version: '1', mode: 'managed', capabilities: ['dev-sessions'] })
    expect(get.mock.calls.map(([path]) => path)).toEqual(['/workspaces/w1/sites/demo/dev'])
    expect(wrapper.text()).toContain('Start')
    expect(wrapper.text()).not.toContain('Git')
    expect(wrapper.text()).not.toContain('New component')
    session.expired.value = true
    await flushPromises()
    expect(close).toHaveBeenCalledOnce()
    expect(wrapper.find('button').exists()).toBe(false)
    wrapper.unmount()
  })
})
