import { mount } from '@vue/test-utils'
import { describe, expect, it } from 'vitest'
import ConfigEditor from '../components/config/ConfigEditor.vue'
import type { EffectiveConfig } from '../types/api'

const effective: EffectiveConfig = {
  config: { workspace: { defaultRoot: '/apps' }, prompts: { defaultLayerSelection: ['content'] }, repos: {}, modules: {} },
  sources: { 'workspace.defaultRoot': 'global' },
}

describe('configuration flow', () => {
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
