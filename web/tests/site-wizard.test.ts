import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import SiteWizard from '../components/provision/SiteWizard.vue'
import SiteProvisionForm from '../components/provision/SiteProvisionForm.vue'
import LayerWizard from '../components/provision/LayerWizard.vue'

async function openEditorStep() {
  const wrapper = mount(SiteProvisionForm, { props: {
    modules: ['content', 'auth'], defaultModules: ['content', 'auth'],
  } })
  await wrapper.get('[name=name]').setValue('studio')
  await wrapper.get('[name=dbLoginPrefix]').setValue('ac')
  await wrapper.get('form').trigger('submit')
  await wrapper.get('form').trigger('submit')
  return wrapper
}

describe('site provisioning wizard', () => {
  it.each([
    ['https://github.com/kangu/CouchFusion-StarterApp.git', true],
    ['https://example.test/team/starter.git', false],
  ] as const)('reviews the production builds from %s before submitting', async (starterUrl, required) => {
    const wrapper = mount(SiteWizard, { props: { open: true, starterUrl } })
    await wrapper.get('[name=name]').setValue('store')
    await wrapper.get('[name=dbLoginPrefix]').setValue('ab')
    const form = wrapper.get('form')
    await form.trigger('submit')
    expect(wrapper.find('[name=requireSplitBuilds]').exists()).toBe(false)
    await form.trigger('submit')
    expect(wrapper.text()).toContain('Production builds')
    expect(wrapper.text()).toContain('separate, restricted URL')
    const checkbox = () => wrapper.get<HTMLInputElement>('[name=requireSplitBuilds]')
    expect(checkbox().element.checked).toBe(required)
    await checkbox().setValue(true)
    await wrapper.get('.site-actions [type=button]').trigger('click')
    await form.trigger('submit')
    expect(checkbox().element.checked).toBe(true)
    await form.trigger('submit')
    expect(wrapper.emitted('submit')?.[0]?.[0]).toMatchObject({ name: 'store', requireSplitBuilds: true })
  })

  it('creates a separate editor, validates confirmation and clears the credentials after submission', async () => {
    const wrapper = await openEditorStep()
    const form = wrapper.get('form')
    expect(wrapper.text()).toContain('Set up your editor account')
    expect(wrapper.text()).toContain('3/4')
    expect(wrapper.get<HTMLInputElement>('[name=editorMode][value=create]').element.checked).toBe(true)
    await wrapper.get('[name=editorUsername]').setValue('../invalid')
    await wrapper.get('[name=editorPassword]').setValue('short')
    expect(wrapper.text()).toContain('12 characters')
    await wrapper.get('[name=editorPassword]').setValue(' secret for writer ')
    await wrapper.get('[name=editorConfirm]').setValue('different password')
    await form.trigger('submit')
    expect(wrapper.text()).toContain('Passwords don’t match')
    await wrapper.get('[name=editorConfirm]').setValue(' secret for writer ')
    expect(wrapper.get('[type=submit]').attributes('disabled')).toBeDefined()
    await wrapper.get('[name=editorUsername]').setValue('writer')
    await form.trigger('submit')
    expect(wrapper.text()).toContain('Review site')
    expect(wrapper.text()).toContain('Create a new editor')
    expect(wrapper.get('.review-list').text()).toMatch(/Sign in as\s*writer/)
    expect(wrapper.html()).not.toContain('secret for writer')
    await form.trigger('submit')
    expect(wrapper.emitted('submit')?.[0]?.[0]).toEqual({
      name: 'studio', dbLoginPrefix: 'ac', branch: 'main', runtime: 'bun', modules: ['content', 'auth'],
      editor: { mode: 'create', username: 'writer', password: ' secret for writer ' },
    })
    for (const field of ['editorUsername', 'editorPassword', 'editorConfirm']) {
      expect(wrapper.get<HTMLInputElement>(`[name=${field}]`).element.value).toBe('')
    }
    await form.trigger('submit')
    expect(wrapper.emitted('submit')).toHaveLength(1)
  })

  it('keeps an existing site editor separate from the private CouchDB login', async () => {
    const wrapper = await openEditorStep()
    const form = wrapper.get('form')
    await wrapper.get('[name=editorPassword]').setValue('new editor secret')
    await wrapper.get('[name=editorMode][value=existing]').setValue(true)
    expect(wrapper.find('[name=editorConfirm]').exists()).toBe(false)
    expect(wrapper.get<HTMLInputElement>('[name=editorPassword]').element.value).toBe('')
    await wrapper.get('button[type=button]').trigger('click')
    await wrapper.get('[data-test=site-login]').setValue(true)
    await wrapper.get('[autocomplete=username]').setValue('dbadmin')
    await wrapper.get('[type=password]').setValue('admin-secret')
    await form.trigger('submit')
    await wrapper.get('[name=editorUsername]').setValue('writer')
    await wrapper.get('[name=editorPassword]').setValue('existing')
    await form.trigger('submit')
    expect(wrapper.text()).toContain('Use an existing account')
    expect(wrapper.get('.review-list').text()).toMatch(/Sign in as\s*writer/)
    expect(wrapper.html()).not.toContain('admin-secret')
    await form.trigger('submit')
    expect(wrapper.emitted('submit')?.[0]?.[0]).toMatchObject({
      username: 'dbadmin', password: 'admin-secret',
      editor: { mode: 'existing', username: 'writer', password: 'existing' },
    })
  })

  it('drops editor fields when Content is removed, on deferral and on session expiry', async () => {
    const wrapper = await openEditorStep()
    const form = wrapper.get('form')
    await wrapper.get('[name=editorUsername]').setValue('private-name')
    await wrapper.get('[name=editorPassword]').setValue('private-password')
    await wrapper.get('button[type=button]').trigger('click')
    const content = wrapper.get('input[type=checkbox]')
    await content.setValue(false)
    await form.trigger('submit')
    expect(wrapper.text()).toContain('Review site')
    expect(wrapper.text()).not.toContain('Editor account')
    await wrapper.get('button[type=button]').trigger('click')
    await wrapper.get('input[type=checkbox]').setValue(true)
    await form.trigger('submit')
    expect(wrapper.get<HTMLInputElement>('[name=editorUsername]').element.value).toBe('')
    await wrapper.get('[name=editorPassword]').setValue('private-password')
    await wrapper.get('[name=editorMode][value=later]').setValue(true)
    expect(wrapper.find('[type=password]').exists()).toBe(false)
    await wrapper.get('[name=editorMode][value=create]').setValue(true)
    expect(wrapper.get<HTMLInputElement>('[name=editorPassword]').element.value).toBe('')
    await wrapper.get('[name=editorUsername]').setValue('private-name')
    await wrapper.get('[name=editorPassword]').setValue('private-password')
    await wrapper.setProps({ expired: true })
    expect(wrapper.find('form').exists()).toBe(false)
    expect(wrapper.html()).not.toContain('private-')
    await wrapper.setProps({ expired: false })
    expect(wrapper.get<HTMLInputElement>('[name=editorPassword]').element.value).toBe('')
  })

  it('shows the workspace runtime and allows an independent site choice', async () => {
    const wrapper = mount(SiteWizard, { props: { open: true, defaultRuntime: 'node' } })
    expect(wrapper.get<HTMLSelectElement>('[name=runtime]').element.value).toBe('node')
    await wrapper.get('[name=runtime]').setValue('bun')
    await wrapper.get('[name=name]').setValue('studio')
    await wrapper.get('[name=dbLoginPrefix]').setValue('ac')
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.text()).toContain('Bun')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('submit')?.[0]?.[0]).toMatchObject({ runtime: 'bun' })
  })

  it('uses a site login only for Auth and clears it after submission', async () => {
    const wrapper = mount(SiteProvisionForm, { props: { modules: ['auth'], defaultModules: ['auth'] } })
    const form = wrapper.get('form')
    await wrapper.get('[name=name]').setValue('studio')
    await wrapper.get('[name=dbLoginPrefix]').setValue('ac')
    await form.trigger('submit')
    expect(wrapper.find('[type=password]').exists()).toBe(false)
    await wrapper.get('[data-test=site-login]').setValue(true)
    await form.trigger('submit')
    expect(wrapper.get('[type=submit]').attributes('disabled')).toBeDefined()
    await wrapper.get('[autocomplete=username]').setValue('test-admin')
    await wrapper.get('[type=password]').setValue('sample-secret')
    await form.trigger('submit')
    expect(wrapper.text()).toContain('Review site')
    expect(wrapper.html()).not.toContain('sample-secret')
    expect(wrapper.html()).not.toContain('test-admin')
    await form.trigger('submit')
    expect(wrapper.emitted('submit')?.[0]?.[0]).toMatchObject({ modules: ['auth'], username: 'test-admin', password: 'sample-secret' })
    expect(wrapper.get<HTMLInputElement>('[type=password]').element.value).toBe('')
    expect(wrapper.get<HTMLInputElement>('[autocomplete=username]').element.value).toBe('')
    expect(wrapper.get('[type=submit]').attributes('disabled')).toBeDefined()
    await wrapper.get('input[type=checkbox]').setValue(false)
    expect(wrapper.find('[type=password]').exists()).toBe(false)
    await form.trigger('submit')
    await form.trigger('submit')
    expect(wrapper.emitted('submit')?.[1]?.[0]).toEqual({ name: 'studio', runtime: 'bun', dbLoginPrefix: 'ac', branch: 'main', modules: [] })
  })

  it('drops the draft login when Auth is removed or the stored login is restored', async () => {
    const wrapper = mount(SiteProvisionForm, { props: { modules: ['auth'], defaultModules: ['auth'] } })
    await wrapper.get('[name=name]').setValue('studio')
    await wrapper.get('[name=dbLoginPrefix]').setValue('ac')
    await wrapper.get('form').trigger('submit')
    for (const control of ['[data-test=site-login]', 'input[type=checkbox]']) {
      await wrapper.get('[data-test=site-login]').setValue(true)
      expect(wrapper.get<HTMLInputElement>('[type=password]').element.value).toBe('')
      await wrapper.get('[type=password]').setValue('test-only')
      await wrapper.get(control).setValue(false)
      if (control.startsWith('input')) await wrapper.get(control).setValue(true)
    }
    expect(wrapper.get<HTMLInputElement>('[data-test=site-login]').element.checked).toBe(false)
    await wrapper.get('form').trigger('submit')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('submit')?.[0]?.[0]).toEqual({ name: 'studio', runtime: 'bun', dbLoginPrefix: 'ac', branch: 'main', modules: ['auth'] })
  })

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
    if (required.length) {
      await wrapper.get('[value=later]').setValue(true)
      await wrapper.get('form').trigger('submit')
    }
    expect(wrapper.text()).toContain('ac-')
    await wrapper.get('form').trigger('submit')
    expect(wrapper.emitted('submit')?.[0]).toEqual([{ name: 'store', runtime: 'bun', dbLoginPrefix: 'ac', modules: expected, branch: 'release/sites' }])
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
      runtime: 'bun',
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
  await wrapper.get('[value=later]').setValue(true)
  await wrapper.get('form').trigger('submit')
  expect(wrapper.text()).toContain('Configure later')
  await wrapper.get('form').trigger('submit')
  expect(wrapper.emitted('submit')?.[0]?.[0]).toMatchObject({ modules: ['content', 'auth'] })
  expect(wrapper.emitted('submit')?.[0]?.[0]).not.toHaveProperty('editor')
})
