import { mount, flushPromises } from '@vue/test-utils'
import { afterEach, describe, expect, it, vi } from 'vitest'
import type { Component } from 'vue'

const mode = vi.hoisted(() => ({ preview: true }))
vi.mock('../../internal/homepage/starter/app/composables/useLanding', () => ({
  useLanding: () => ({
    field: (path: string) => mode.preview ? path : null,
    isInlinePreview: mode.preview,
    picture: (src: string) => src,
    destination: (href?: string) => href,
  }),
}))

type LandingPage = { body: Array<[string, Record<string, unknown>]> }
type Block = { default: Component; builderFieldMeta: Record<string, { localized?: boolean; ui?: { component?: string } }> }
const modules = import.meta.glob<Block>('../../internal/homepage/starter/app/components/content/*.vue', { eager: true })
const blocks = Object.fromEntries(Object.entries(modules).map(([path, block]) => [
  path.split('/').pop()!.replace('.vue', '').replace(/([a-z])([A-Z])/g, '$1-$2').toLowerCase(), block,
]))
const templates = import.meta.glob<{ default: LandingPage }>('../../internal/homepage/templates/*.json', { eager: true })
const documents = Object.values(templates).map(file => file.default)

function propsFor(id: string) {
  return documents.flatMap(doc => doc.body).find(([name]) => name === id)![1]
}
function render(id: string, values = propsFor(id)) {
  const { __builderSectionId, ...props } = values
  return mount(blocks[id]!.default, { props })
}

function valueAt(props: Record<string, unknown>, path: string) {
  return path.split('.').reduce<unknown>((object, key) => (object as Record<string, unknown>)[key], props)
}

afterEach(() => {
  mode.preview = true
  vi.unstubAllGlobals()
})

describe('starter page component contracts', () => {
  it('resolves every seed section and renders public pages without inline markers', () => {
    mode.preview = false
    const used = new Set<string>()
    expect(documents).toHaveLength(3)
    for (const page of documents) {
      const links: string[] = []
      const anchors = new Set<string>()
      for (const [id, props] of page.body) {
        used.add(id)
        const wrapper = render(id, props)
        expect(wrapper.find('[data-prop-id]').exists()).toBe(false)
        for (const image of wrapper.findAll('img')) {
          expect(image.attributes('src')).toMatch(/^\/images\/starter\/.+\.webp$/)
          expect(image.attributes('alt')?.length).toBeGreaterThan(10)
        }
        links.push(...wrapper.findAll('a[href^="#"]').map(link => link.attributes('href')!))
        if (wrapper.attributes('id')) anchors.add('#' + wrapper.attributes('id'))
        wrapper.unmount()
      }
      for (const link of links) expect(anchors.has(link), link).toBe(true)
    }
    expect([...used].sort()).toEqual(Object.keys(blocks).sort())
  })

  it('binds every line of sample copy to its own editable field', () => {
    for (const [id, props] of documents.flatMap(doc => doc.body)) {
      const wrapper = render(id, props)
      const text = document.createTreeWalker(wrapper.element, NodeFilter.SHOW_TEXT)
      let checked = 0
      for (let node = text.nextNode(); node; node = text.nextNode()) {
        const copy = node.textContent!.trim()
        if (!/[\p{L}\p{N}]/u.test(copy)) continue // decorative arrows
        const path = node.parentElement?.getAttribute('data-prop-id')
        expect(path, id + ' ' + copy).toBeTruthy()
        expect(valueAt(props, path!), id + ' ' + path).toBe(copy)
        if (path !== 'email' && path !== 'brand') {
          const field = path!.replace(/\.\d+\./g, '.')
          expect(blocks[id]!.builderFieldMeta[field]?.localized, id + ' ' + path).toBe(true)
        }
        checked++
      }
      expect(checked, id).toBeGreaterThan(0)
      wrapper.unmount()
    }
  })

  it('marks photos, nested fields and repeated link labels at their actual schema paths', () => {
    for (const [id, key] of [['site-masthead', 'links'], ['portfolio-index', 'projects']] as const) {
      const entries = [0, 1].map(i => ({ label: 'The same label', href: '#' + i, image: '/photo-' + i, imageAlt: 'Description' }))
      const wrapper = render(id, { [key]: entries })
      for (const i of [0, 1]) {
        const path = key + '.' + i + '.'
        const link = wrapper.get('a[data-prop-id="' + path + 'href"]')
        expect(link.get('[data-prop-id="' + path + 'label"]').text()).toBe('The same label')
        expect(link.attributes('href')).toBe('#' + i)
        if (key === 'projects') {
          expect(link.get('figure').attributes('data-prop-id')).toBe(path + 'image')
          expect(link.get('img').attributes('data-prop-id')).toBe(path + 'imageAlt')
        }
      }
      wrapper.unmount()
    }
    for (const page of documents) for (const [id, props] of page.body) {
      const wrapper = render(id, props)
      const schema = blocks[id]!.builderFieldMeta
      for (const image of wrapper.findAll('img')) {
        // The live editor resolves a marked ancestor before the image's own
        // marker. A link around a photo must not steal the image picker.
        const owner = image.element.parentElement?.closest('[data-prop-id]') ?? image.element
        const path = owner.getAttribute('data-prop-id')!
        const field = path.replace(/\.\d+\./g, '.')
        expect(image.attributes('src')).toBe(valueAt(props, path))
        expect(schema[field]?.ui?.component, id + ' ' + field).toBe('ContentImageField')
        const alt = field === 'alternateImage' ? 'alternateAlt' : field + 'Alt'
        expect(image.attributes('alt')).toBe(valueAt(props, field === 'alternateImage' ? alt : path + 'Alt'))
        expect(schema[alt]?.localized).toBe(true)
      }
      for (const node of wrapper.findAll('[data-prop-id]')) {
        const path = node.attributes('data-prop-id')!
        expect(valueAt(props, path), id + ' ' + path).toBeDefined()
      }
      wrapper.unmount()
    }
  })

  it('keeps alternate views reachable, including after an editor shortens a list', async () => {
    const lamp = render('product-switch')
    await lamp.get('button').trigger('click')
    expect(lamp.get('img[aria-hidden="false"]').attributes('data-prop-id')).toBe('alternateImage')
    expect(lamp.get('button').attributes('data-prop-id')).toBe('secondLabel')
    await lamp.setProps({ alternateImage: '' })
    expect(lamp.get('img[aria-hidden="false"]').attributes('data-prop-id')).toBe('image')
    expect(lamp.find('button').exists()).toBe(false)
    const options = render('image-choices')
    await options.get('[data-prop-id="items.1.label"]').trigger('click')
    expect(options.get('img[aria-hidden="false"]').attributes('data-prop-id')).toBe('items.1.image')
    expect(options.get('[data-prop-id="items.1.text"]').text()).toBeTruthy()
    await options.setProps({ items: [] })
    expect(options.find('img').exists()).toBe(false)
    lamp.unmount()
    options.unmount()
  })

  it('copies the chosen editable prompt and has a manual fallback without clipboard access', async () => {
    const writeText = vi.fn().mockResolvedValue(undefined)
    vi.stubGlobal('navigator', { clipboard: { writeText } })
    const wrapper = render('prompt-guide')
    const button = wrapper.findAll('button')[1]!
    await button.trigger('click')
    await flushPromises()
    expect(writeText).toHaveBeenCalledWith(wrapper.get('[data-prop-id="items.1.prompt"]').text())
    expect(wrapper.get('[data-prop-id="copiedLabel"]').text()).toBe('Copied')
    writeText.mockRejectedValue(new Error('Clipboard disabled'))
    await button.trigger('click')
    await flushPromises()
    expect(wrapper.get('[data-prop-id="fallbackLabel"]').text()).toContain('copy')
    wrapper.unmount()
  })
})
