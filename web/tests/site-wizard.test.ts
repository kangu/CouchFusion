import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import SiteWizard from '../components/provision/SiteWizard.vue'
import SiteProvisionForm from '../components/provision/SiteProvisionForm.vue'
import LayerWizard from '../components/provision/LayerWizard.vue'

describe('site provisioning wizard', () => {
  it('only reviews names that match the actual site or layer directory', async () => {
    const site = mount(SiteProvisionForm)
    const layer = mount(LayerWizard, { props: { open: true } })
    await site.get('[name=dbLoginPrefix]').setValue('ab')
    for (const wrapper of [site, layer]) {
      for (const name of ['Core Site', '../unsafe', '-bad', 'bad-', '---', 'my_site']) {
        await wrapper.get('input').setValue(name)
        await wrapper.get('form').trigger('submit')
        expect(wrapper.text()).toContain('lowercase letters')
        expect(wrapper.get('button[type=submit]').attributes('disabled')).toBeDefined()
      }
      await wrapper.get('input').setValue('help-center2')
      expect(wrapper.get('button[type=submit]').attributes('disabled')).toBeUndefined()
    }
  })

  it.each([
    { selected: ['search'], required: [], expected: ['search'] },
    { selected: [], required: [], expected: [] },
    { selected: ['search', 'auth'], required: ['content', 'auth'], expected: ['content', 'auth', 'search'] },
  ])('uses the starter branch and selected catalog modules $selected', async ({ selected, required, expected }) => {
    const wrapper = mount(SiteWizard, { props: {
      open: true, modules: ['search', 'auth', 'content'], defaultModules: selected, requiredModules: required, defaultBranch: 'release/sites',
    } })
    await wrapper.get('[name=name]').setValue('store')
    await wrapper.get('[name=dbLoginPrefix]').setValue('ac')
    expect(wrapper.get<HTMLInputElement>('[name=branch]').element.value).toBe('release/sites')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('search')
    expect(wrapper.text()).not.toContain('commerce')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('ac-')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('submit')?.[0]).toEqual([{ name: 'store', dbLoginPrefix: 'ac', modules: expected, branch: 'release/sites' }])
  })

  it('uses the configured layer branch and submits only once while busy', async () => {
    const wrapper = mount(LayerWizard, { props: { open: true, defaultBranch: 'feature/layers' } })
    await wrapper.get('input').setValue('search')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('feature/layers')
    await wrapper.get('form').trigger('submit')
    await wrapper.setProps({ busy: true })
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('submit')).toEqual([[{ name: 'search', branch: 'feature/layers' }]])
  })

  it('requires a blank-by-default two-letter database login prefix and submits it raw', async () => {
    const wrapper = mount(SiteWizard, { props: { open: true, modules: ['content'] } })
    const prefix = wrapper.get<HTMLInputElement>('[name="dbLoginPrefix"]')
    const form = wrapper.get('form')

    expect(prefix.element.value).toBe('')
    expect(prefix.attributes()).toMatchObject({
      required: '',
      minlength: '2',
      maxlength: '2',
      pattern: '[a-z]{2}',
    })
    expect(wrapper.get<HTMLButtonElement>('button[type="submit"]').element.disabled).toBe(true)

    await wrapper.get('[name="name"]').setValue('catalog')
    await prefix.setValue('A1')
    await form.trigger('submit')
    expect(wrapper.text()).toContain('Site provisioning · 1/3')

    await prefix.setValue('ac')
    await form.trigger('submit')
    expect(wrapper.text()).toContain('Optional modules')

    await form.trigger('submit')
    expect(wrapper.text()).toContain('Review site')
    expect(wrapper.text()).toContain('ac-')

    await form.trigger('submit')
    expect(wrapper.emitted('submit')?.[0]).toEqual([{
      name: 'catalog',
      modules: [],
      dbLoginPrefix: 'ac',
      branch: 'main',
    }])
  })
})

it('submits only the reviewed layer name and branch', async () => {
  const wrapper = mount(LayerWizard, { props: { open: true } })
  await wrapper.get('input').setValue('search')
  await wrapper.get('form').trigger('submit')
  expect(wrapper.emitted('submit')).toBeUndefined()
  await wrapper.get('form').trigger('submit')
  expect(wrapper.emitted('submit')?.[0]).toEqual([{ name: 'search', branch: 'main' }])
})

it('locks Content and Auth into onboarding site submissions', async () => {
  const wrapper = mount(SiteProvisionForm, { props: { modules: ['content', 'auth', 'commerce'], requiredModules: ['content', 'auth'] } })
  await wrapper.get('[name="name"]').setValue('catalog')
  await wrapper.get('[name="dbLoginPrefix"]').setValue('ac')
  await wrapper.get('form').trigger('submit')
  expect(wrapper.findAll('input[disabled]')).toHaveLength(2)
  await wrapper.get('form').trigger('submit')
  await wrapper.get('form').trigger('submit')
  expect(wrapper.emitted('submit')?.[0]?.[0]).toMatchObject({ modules: ['content', 'auth'] })
})
