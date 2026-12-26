import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import WorkspaceDialog from '../components/workspaces/WorkspaceDialog.vue'

describe('workspace flows', () => {
  it.each(['/Team Sites', 'D:\\My sites\\Apps', 'C:/Projects and Sites', '\\\\server\\team share\\apps'])('uses a configured root and branch at %s only to initialize', async (defaultRoot) => {
    const props = { open: true, defaultRoot, defaultBranch: 'feature/base' }
    const register = mount(WorkspaceDialog, { props: { ...props, mode: 'register' } })
    expect(register.get<HTMLInputElement>('[name=root]').element.value).toBe('')
    await register.get('[name=root]').setValue(defaultRoot)
    await register.get('form').trigger('submit')
    expect(register.emitted('submit')?.[0]).toEqual([{ name: '', root: defaultRoot }])
    const initialize = mount(WorkspaceDialog, { props: { ...props, mode: 'initialize' } })
    expect(initialize.get<HTMLInputElement>('[name=root]').element.value).toBe(defaultRoot)
    await initialize.get('form').trigger('submit')
    await initialize.get('[data-test=confirm-initialize]').trigger('click')
    expect(initialize.emitted('submit')?.[0]).toEqual([{ name: '', root: defaultRoot, layerBranch: 'feature/base' }])
  })

  it('requires an exact path even when the configured root is the current directory', async () => {
    const wrapper = mount(WorkspaceDialog, { props: { open: true, mode: 'initialize', defaultRoot: '.' } })
    expect(wrapper.get<HTMLInputElement>('[name=root]').element.value).toBe('')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.find('[data-test=confirm-initialize]').exists()).toBe(false)
  })

  it('keeps registration explicit and submits the entered absolute path', async () => {
    const wrapper = mount(WorkspaceDialog, { props: { mode: 'register', open: true } })
    await wrapper.get('[name="root"]').setValue('/work/couchfusion')
    await wrapper.get('[name="name"]').setValue('Storefront')
    await wrapper.get('form').trigger('submit')

    expect(wrapper.emitted('submit')?.[0]).toEqual([{ root: '/work/couchfusion', name: 'Storefront' }])
  })

  it('reviews initialization before emitting a filesystem operation', async () => {
    const wrapper = mount(WorkspaceDialog, { props: { mode: 'initialize', open: true } })
    expect(wrapper.find('input[type="checkbox"]').exists()).toBe(false)
    await wrapper.get('[name="root"]').setValue('/work/new-stack')
    await wrapper.get('[name="name"]').setValue('New stack')
    await wrapper.get('[name="layerBranch"]').setValue('main')
    await wrapper.get('form').trigger('submit')

    expect(wrapper.text()).toContain('Review initialization')
    expect(wrapper.text()).toContain('public website and private admin tools')
    expect(wrapper.emitted('submit')).toBeUndefined()
    await wrapper.get('[data-test="confirm-initialize"]').trigger('click')
    expect(wrapper.emitted('submit')?.[0]).toEqual([{ root: '/work/new-stack', name: 'New stack', layerBranch: 'main' }])
  })

  it('lets someone register the same folder instead of retrying initialization', async () => {
    const wrapper = mount(WorkspaceDialog, { props: { mode: 'initialize', open: true } })
    await wrapper.get('[name="root"]').setValue('/work/existing')
    await wrapper.get('form').trigger('submit')

    await wrapper.setProps({ mode: 'register' })
    expect(wrapper.find('[data-test="confirm-initialize"]').exists()).toBe(false)
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('submit')).toEqual([[{ root: '/work/existing', name: '' }]])
  })
})
