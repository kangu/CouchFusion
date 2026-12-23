import { describe, expect, it, vi } from 'vitest'
import { createBootstrap } from '../composables/useBootstrap'
import { createApiSession } from '../composables/useApi'

describe('local workbench capabilities', () => {
  it.each([
    [{ version: '0.6.0' }, true],
    [{ backend: 'go', version: '0.6.0' }, true],
    [{ backend: 'rust', version: '0.6.0' }, false],
    [{ backend: 'other', version: '1' }, false],
    [{ version: '0.6.0', workspaceId: 'managed' }, false],
    [{}, false],
  ])('only enables configuration for known legacy local responses %j', async (value, local) => {
    const bootstrap = createBootstrap({ get: vi.fn().mockResolvedValue(value) })
    const pending = bootstrap.load()
    expect(bootstrap.isLocal.value).toBe(false)
    await pending
    expect(bootstrap.isLocal.value).toBe(local)
  })

  it.each([
    [{ version: '1', mode: 'local' }, true, false],
    [{ version: '1', mode: 'local', backend: 'go', capabilities: [] }, true, false],
    [{ version: '1', mode: 'managed' }, false, true],
    [{ version: '1', mode: 'managed', backend: 'go' }, false, true],
    [{ version: '1', mode: 'managed', backend: 'rust' }, false, true],
    [{ version: '1', backend: 'rust' }, false, true],
    [{ version: '1', mode: 'other', backend: 'go' }, false, false],
    [{ version: '1', mode: 'local', backend: 'rust' }, false, false],
    [{ version: '1', mode: 'local', workspaceId: 'managed' }, false, false],
    [{ version: '1', backend: 'go', workspaceId: 'managed' }, false, false],
    [{ version: '1', backend: 'go', capabilities: ['dev-sessions'] }, false, false],
    [{ version: '1', mode: null, backend: 'go' }, false, false],
    [{ version: '', mode: 'managed' }, false, false],
  ])('resolves deployment mode without guessing from a language %j', async (info, local, managed) => {
    const bootstrap = createBootstrap({ get: vi.fn().mockResolvedValue(info) })
    await bootstrap.load()
    expect(bootstrap.isLocal.value).toBe(local)
    expect(bootstrap.isManaged.value).toBe(managed)
  })

  it('only exposes advertised operations during a valid managed session', async () => {
    const session = createApiSession()
    const get = vi.fn()
      .mockResolvedValueOnce({ version: '1', mode: 'managed', capabilities: ['services'] })
      .mockResolvedValueOnce({ version: '1', mode: 'managed', capabilities: 'services' })
      .mockResolvedValueOnce({ version: '1', mode: 'unknown', capabilities: ['services'] })
    const bootstrap = createBootstrap({ get }, session)
    await bootstrap.load()
    expect(bootstrap.has('services')).toBe(true)
    expect(bootstrap.has('prod-releases')).toBe(false)
    session.expired.value = true
    expect(bootstrap.has('services')).toBe(false)
    expect(bootstrap.isManaged.value).toBe(false)
    await bootstrap.load(true)
    expect(bootstrap.has('services')).toBe(false)
    await bootstrap.load(true)
    expect(bootstrap.has('services')).toBe(false)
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
