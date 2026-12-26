import { useAttrs } from 'vue'
import { useContentPropId } from '#content/app/composables/useContentPropId'
import { withImageKitTransformations } from '#imagekit/utils/transform'
import '../assets/css/landing/blocks.css'

/** Keep Builder focus paths and optional image adjustments out of public markup. */
export function useLanding() {
  const { resolveContentPropId: field, isInlinePreview } = useContentPropId()
  const attrs = useAttrs()
  const endpoint = useRuntimeConfig().public.imagekit?.urlEndpoint

  /** Local artwork works without ImageKit. The editor keeps transforms beside the original URL. */
  function picture(source: string, key = 'image', item: object = attrs) {
    const values = item as Record<string, unknown>
    const companion = key + 'ImagekitTransforms'
    const transforms = values[companion] ?? values[companion.replace(/[A-Z]/g, c => '-' + c.toLowerCase())]
    if (!source) return source
    // The layer leaves local photos and external URLs unchanged and resolves
    // ImageKit paths even when an editor has not applied any transformations.
    return withImageKitTransformations(source, { transformations: typeof transforms === 'string' ? transforms : '', endpoint })
  }

  /** Allow in-page, site, email, phone and web destinations in editable links. */
  function destination(href?: string) {
    const value = href?.trim()
    return value && /^(?:#|\/(?!\/)|https?:\/\/|mailto:|tel:)/i.test(value) ? value : undefined
  }

  return { field, isInlinePreview, picture, destination }
}
