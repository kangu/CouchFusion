import { flushPromises, mount } from '@vue/test-utils'
import { describe, expect, it, vi } from 'vitest'
import JobStatus from '../components/activity/JobStatus.vue'
import LogViewer from '../components/activity/LogViewer.vue'

describe('activity surfaces', () => {
  const installed = { id: 'setup1', type: 'dependency.install.couchdb', status: 'succeeded' as const, createdAt: '', events: [] }

  it('retrieves a password only on demand and clears it on dismissal', async () => {
    const post = vi.fn().mockResolvedValue({ secret: 'private-test-value' })
    vi.stubGlobal('useApi', () => ({ post }))
    const wrapper = mount(JobStatus, { props: { job: installed, allowHandoff: true } })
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
    const wrapper = mount(JobStatus, { props: { job: installed, allowHandoff: true } })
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
    await wrapper.setProps({ allowHandoff: true, job: { ...installed, status: 'failed' } })
    expect(wrapper.find('button').exists()).toBe(false)
    await wrapper.setProps({ job: { ...installed, type: 'dependency.install.git' } })
    expect(wrapper.find('button').exists()).toBe(false)
  })

  it('distinguishes a finished job from an interrupted connection', () => {
    const wrapper = mount(LogViewer, { props: { events: [], complete: true, connected: false } })
    expect(wrapper.text()).toContain('Final output')
    expect(wrapper.text()).not.toContain('Reconnecting')
  })

  it('offers cancellation only while a job is active', async () => {
    const wrapper = mount(JobStatus, { props: { job: { id: 'j1', type: 'site.create', status: 'running', createdAt: '2026-07-14', events: [] } } })
    await wrapper.get('button').trigger('click')
    expect(wrapper.emitted('cancel')?.[0]).toEqual(['j1'])
    await wrapper.setProps({ job: { id: 'j1', type: 'site.create', status: 'succeeded', createdAt: '2026-07-14', events: [] } })
    expect(wrapper.find('button').exists()).toBe(false)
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
