import { flushPromises, mount } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import HomepageChooser from '../components/provision/HomepageChooser.vue'
import { ApiClientError } from '../composables/useApi'

const sitePath = '/workspaces/local/sites/shop'
const choices = [
  { id: 'empty', name: 'Empty site', description: 'No homepage' },
  { id: 'forma', name: 'Forma', description: 'Product' },
]
const emptySite = { id: 'shop', homepage: { template: 'empty', name: 'Empty site' } }
function chooser() {
  const post = vi.fn()
  const get = vi.fn()
  vi.stubGlobal('useApi', () => ({ get, post }))
  const wrapper = mount(HomepageChooser, { props: { sitePath, choices } })
  return { wrapper, post, get }
}

afterEach(() => vi.unstubAllGlobals())

describe('homepage setup', () => {
  it('requires an explicit selection and submits the empty choice only once', async () => {
    const { wrapper, post } = chooser()
    await wrapper.get('form').trigger('submit')
    expect(post).not.toHaveBeenCalled()
    expect(wrapper.findAll('button.preview')).toHaveLength(1)
    await wrapper.get('input[value="empty"]').setValue(true)
    expect(wrapper.text()).toContain('No page will be created')
    let finish!: () => void
    post.mockReturnValue(new Promise(resolve => { finish = () => resolve(emptySite) }))
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    expect(post).toHaveBeenCalledTimes(1)
    expect(post).toHaveBeenCalledWith(sitePath + '/homepage', { template: 'empty' })
    expect(wrapper.get('fieldset').attributes()).toHaveProperty('disabled')
    finish()
    await flushPromises()
    expect(wrapper.emitted('configured')).toEqual([[emptySite]])
  })

  it('keeps the selection on failure and ignores a late response from a different site', async () => {
    const { wrapper, post } = chooser()
    post.mockRejectedValueOnce(new Error('Rebuild the registry'))
    await wrapper.get('input[value="forma"]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(wrapper.get('[role="alert"]').text()).toBe('Rebuild the registry')
    expect(wrapper.get('button[type="submit"]').text()).toBe('Use Forma')
    let finish!: () => void
    post.mockReturnValue(new Promise(resolve => { finish = () => resolve({ id: 'shop' }) }))
    await wrapper.get('form').trigger('submit')
    await wrapper.setProps({ sitePath: sitePath + '2' })
    finish()
    await flushPromises()
    expect(wrapper.emitted('configured')).toBeUndefined()
  })

  it('uses the choice already committed in another tab without overwriting it', async () => {
    const { wrapper, post, get } = chooser()
    post.mockRejectedValue(new ApiClientError({ code: 'conflict', message: 'Already configured' }))
    get.mockResolvedValue(emptySite)
    await wrapper.get('input[value="forma"]').setValue(true)
    await wrapper.get('form').trigger('submit')
    await flushPromises()
    expect(post).toHaveBeenCalledTimes(1)
    expect(get).toHaveBeenCalledWith(sitePath)
    expect(wrapper.emitted('configured')).toEqual([[emptySite]])
    expect(wrapper.find('[role="alert"]').exists()).toBe(false)
  })
})
