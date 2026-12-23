import { describe, expect, it, vi } from 'vitest'
import { createBootstrap } from '../composables/useBootstrap'

describe('local workbench capabilities', () => {
  it.each([
    [{ version: '0.6.0' }, true],
    [{ backend: 'go', version: '0.6.0' }, true],
    [{ backend: 'rust', version: '0.6.0' }, false],
    [{ backend: 'other', version: '1' }, false],
    [{ version: '0.6.0', workspaceId: 'managed' }, false],
    [{}, false],
  ])('only enables configuration after a recognized Go response %j', async (value, local) => {
    const bootstrap = createBootstrap({ get: vi.fn().mockResolvedValue(value) })
    const pending = bootstrap.load()
    expect(bootstrap.isLocal.value).toBe(false)
    await pending
    expect(bootstrap.isLocal.value).toBe(local)
  })

  it('disables local actions during refresh and on failed bootstrap', async () => {
    const get = vi.fn().mockResolvedValueOnce({ version: '0.6.0' }).mockRejectedValue(new Error('Expired session'))
    const bootstrap = createBootstrap({ get })
    await bootstrap.load()
    expect(bootstrap.isLocal.value).toBe(true)
    const retry = bootstrap.load(true)
    expect(bootstrap.isLocal.value).toBe(false)
    await retry
    expect(bootstrap.isLocal.value).toBe(false)
    expect(bootstrap.error.value).toBe('Expired session')
  })
})
