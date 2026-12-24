import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import JobStatus from '../components/activity/JobStatus.vue'
import LogViewer from '../components/activity/LogViewer.vue'
import Activity from '../pages/activity.vue'
import { useActivityStore } from '../composables/useActivityStore'
import { ref } from 'vue'

describe('activity surfaces', () => {
  const installed = { id: 'setup1', type: 'dependency.install.couchdb', status: 'succeeded' as const, createdAt: '', events: [] }

  it('removes cancellation and password actions from cached jobs when the local session expires', async () => {
    const isLocal = ref(true)
    const jobs = [{ ...installed, id: 'running', status: 'running' }, installed]
    const get = vi.fn().mockResolvedValue(jobs)
    const post = vi.fn()
    const unsubscribe = vi.fn()
    vi.stubGlobal('useState', () => ref([]))
    vi.stubGlobal('useApi', () => ({ get, post }))
    vi.stubGlobal('useWorkspace', () => ({ workspaces: ref([]) }))
    vi.stubGlobal('useActivity', () => ({ subscribe: () => unsubscribe }))
    vi.stubGlobal('useActivityStore', useActivityStore)
    vi.stubGlobal('useBootstrap', () => ({ isLocal, isManaged: ref(false) }))
    const wrapper = mount(Activity, { global: { components: { JobStatus, LogViewer } } })
    try {
      await flushPromises()
      expect(wrapper.text()).toContain('Cancel job')
      expect(wrapper.text()).toContain('Show password once')
      isLocal.value = false
      await flushPromises()
      expect(wrapper.text()).not.toContain('Cancel job')
      expect(wrapper.text()).not.toContain('Show password once')
      expect(post).not.toHaveBeenCalled()
      expect(unsubscribe).toHaveBeenCalledOnce()
    } finally {
      wrapper.unmount()
      vi.unstubAllGlobals()
    }
  })

  it('recovers a failed snapshot read even when the stream stays open and quiet', async () => {
    vi.useFakeTimers()
    const get = vi.fn().mockResolvedValueOnce([{ ...installed, status: 'running' }])
      .mockRejectedValueOnce(new Error('offline')).mockResolvedValueOnce(installed)
    const unsubscribe = vi.fn()
    const subscribe = vi.fn().mockReturnValue(unsubscribe)
    vi.stubGlobal('useState', () => ref([]))
    vi.stubGlobal('useApi', () => ({ get }))
    vi.stubGlobal('useWorkspace', () => ({ workspaces: ref([]) }))
    vi.stubGlobal('useActivity', () => ({ subscribe }))
    vi.stubGlobal('useActivityStore', useActivityStore)
    vi.stubGlobal('useBootstrap', () => ({ isLocal: ref(true), isManaged: ref(false) }))
    const wrapper = mount(Activity, { global: { components: { JobStatus, LogViewer } } })
    try {
      await flushPromises()
      expect(subscribe).toHaveBeenCalledOnce()
      await subscribe.mock.calls[0]![2]()
      expect(wrapper.text()).toContain('Reconnecting')
      await vi.advanceTimersByTimeAsync(2000)
      expect(wrapper.text()).toContain('Completed')
      expect(get.mock.calls.map(args => args[0])).toEqual(['/jobs', '/jobs/setup1', '/jobs/setup1'])
      expect(unsubscribe).toHaveBeenCalledOnce()
    } finally {
      wrapper.unmount()
      vi.useRealTimers()
      vi.unstubAllGlobals()
    }
  })

  it('keeps focus order stable and ignores a late running snapshot after completion', () => {
    vi.stubGlobal('useState', () => ref([]))
    const store = useActivityStore()
    store.trackJob({ ...installed, status: 'running' })
    store.trackJob({ ...installed, id: 'setup2' })
    store.trackJob(installed)
    store.trackJob({ ...installed, status: 'running' })
    expect(store.jobs.value.map(job => [job.id, job.status])).toEqual([['setup2', 'succeeded'], ['setup1', 'succeeded']])
  })

  it('identifies a single line of final output', () => {
    const wrapper = mount(LogViewer, { props: { events: [{ id: 1, code: 'done', time: '', text: 'Ready' }], complete: true } })
    expect(wrapper.get('small').text()).toBe('1 line')
  })

  it('retrieves a password only on demand and clears it on dismissal', async () => {
    const post = vi.fn().mockResolvedValue({ secret: 'private-test-value' })
    vi.stubGlobal('useApi', () => ({ post }))
    const wrapper = mount(JobStatus, { props: { job: installed, localActions: true } })
    expect(post).not.toHaveBeenCalled()
    const button = wrapper.get('button')
    await Promise.all([button.trigger('click'), button.trigger('click')])
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith('/jobs/setup1/secret/consume')
    expect(wrapper.text()).toContain('private-test-value')
    expect(JSON.stringify(installed)).not.toContain('private-test-value')
    await wrapper.get('button').trigger('click')
    expect(wrapper.html()).not.toContain('private-test-value')
    expect(wrapper.find('button').exists()).toBe(false)
    wrapper.unmount()
  })

  it('handles an unavailable handoff without showing response details or starting another repair', async () => {
    const post = vi.fn().mockRejectedValue({ code: 'conflict', message: 'private-test-value' })
    vi.stubGlobal('useApi', () => ({ post }))
    const wrapper = mount(JobStatus, { props: { job: installed, localActions: true } })
    await wrapper.get('button').trigger('click')
    await flushPromises()
    expect(wrapper.text()).toMatch(/unavailable/i)
    expect(wrapper.text()).not.toContain('private-test-value')
    expect(wrapper.find('button').exists()).toBe(false)
    expect(post).toHaveBeenCalledTimes(1)
    wrapper.unmount()
  })

  it('never offers a password for managed, failed or unrelated jobs', async () => {
    const wrapper = mount(JobStatus, { props: { job: installed } })
    expect(wrapper.find('button').exists()).toBe(false)
    await wrapper.setProps({ localActions: true, job: { ...installed, status: 'failed' } })
    expect(wrapper.find('button').exists()).toBe(false)
    await wrapper.setProps({ job: { ...installed, type: 'dependency.install.git' } })
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it.each(['failed', 'cancelled'] as const)('guides recovery of a %s CouchDB install without a reveal', (status) => {
    const wrapper = mount(JobStatus, { props: { job: { ...installed, status }, localActions: true } })
    expect(wrapper.text()).toContain('~/.couchfusion/couchdb.env.pending')
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it('distinguishes a finished job from an interrupted connection', () => {
    const wrapper = mount(LogViewer, { props: { events: [], complete: true, connected: false } })
    expect(wrapper.text()).toContain('Final output')
    expect(wrapper.text()).not.toContain('Reconnecting')
  })

  it('offers cancellation only while a job is active', async () => {
    const wrapper = mount(JobStatus, { props: { localActions: true, job: { id: 'j1', type: 'site.create', status: 'running', createdAt: '2026-07-14', events: [] } } })
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('cancel')?.[0]).toEqual(['j1'])
    await wrapper.setProps({ job: { id: 'j1', type: 'site.create', status: 'succeeded', createdAt: '2026-07-14', events: [] } })
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it('identifies a partial site and never suggests blindly running creation again', async () => {
    const job = {
      ...installed, id: 'one', type: 'site.create', workspaceId: 'ws', siteId: 'shop', status: 'failed' as const,
      events: [{ id: 1, code: 'provision.partial', time: '', text: 'Partial' }],
    }
    const wrapper = mount(JobStatus, { props: { job, workspaceName: 'North' } })
    expect(wrapper.text()).toContain('North')
    expect(wrapper.text()).toContain('shop')
    expect(wrapper.text()).toContain('Partially created')
    expect(wrapper.text()).toMatch(/inspect/i)
    await wrapper.setProps({ job: { ...job, status: 'cancelled' } })
    expect(wrapper.text()).toContain('Cancelled')
    expect(wrapper.text()).toMatch(/inspect/i)
    await wrapper.setProps({ job: { ...job, status: 'succeeded', events: [] } })
    expect(wrapper.text()).toContain('Completed')
    expect(wrapper.text()).toMatch(/run locally/i)
  })

  it('keeps task, layer and workspace targets readable and distinct', async () => {
    const job = { ...installed, type: 'workspace.initialize', workspaceId: '/projects/Long name', status: 'failed' as const,
      events: [{ id: 1, code: 'workspace.init.completed', time: '', text: 'Created' }] }
    const wrapper = mount(JobStatus, { props: { job } })
    expect(wrapper.text()).toContain('/projects/Long name')
    expect(wrapper.text()).toMatch(/register/i)
    await wrapper.setProps({ job: { ...installed, type: 'layer.create', layerId: 'search', workspaceId: 'North' } })
    expect(wrapper.text()).toContain('search')
    await wrapper.setProps({ job: { ...installed, type: 'task.run', taskId: 'script:build', siteId: 'site-one' } })
    expect(wrapper.text()).toContain('build')
    expect(wrapper.text()).toContain('site-one')
  })

  it('prevents more cancellation requests while offline or stopping', async () => {
    const job = { ...installed, status: 'running' as const }
    const wrapper = mount(JobStatus, { props: { job, localActions: true, reconnecting: true } })
    expect(wrapper.text()).toMatch(/reconnecting/i)
    expect(wrapper.get('button').attributes('disabled')).toBeDefined()
    await wrapper.setProps({ reconnecting: false, cancelling: true })
    expect(wrapper.get('button').attributes('disabled')).toBeDefined()
    await wrapper.setProps({ job: { ...installed, status: 'stopping' }, cancelling: false })
    expect(wrapper.text()).toContain('current package command')
    expect(wrapper.get('button').attributes('disabled')).toBeDefined()
  })

  it('renders bounded logs and reconnect state accessibly', () => {
    const wrapper = mount(LogViewer, {
      props: {
        connected: false,
        events: Array.from({ length: 510 }, (_, index) => ({ id: index + 1, time: '', code: 'output', text: `line ${index + 1}` })),
      },
    })
    expect(wrapper.text()).toContain('Reconnecting')
    expect(wrapper.text()).not.toContain('line 1\n')
    expect(wrapper.text()).toContain('line 510')
  })
})
