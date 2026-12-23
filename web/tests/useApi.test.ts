import { describe, expect, it, vi } from 'vitest'
import { createApiClient, createApiSession } from '../composables/useApi'
import { createBootstrap } from '../composables/useBootstrap'

describe('useApi', () => {
  it.each([
    [{ version: '1' }, 'local launch link'],
    [{ version: '1', backend: 'rust' }, 'Tailscale'],
    [{ version: '1', mode: 'managed', backend: 'go' }, 'Tailscale'],
    [{ version: '1', mode: 'local' }, 'local launch link'],
    [{ version: '1', mode: 'unknown', backend: 'go' }, 'fresh sign-in link'],
    [undefined, 'fresh sign-in link'],
  ] as const)('uses verified server guidance and blocks local mutations on session loss for %j', async (info, guidance) => {
    const fetcher = vi.fn()
    const session = createApiSession()
    const api = createApiClient(fetcher, session)
    const bootstrap = createBootstrap(api, session)
    if (info) {
      fetcher.mockResolvedValueOnce({ data: info })
      await bootstrap.load()
    }
    fetcher.mockRejectedValueOnce({ response: { status: 401 } })
    await expect(api.get('/workspaces')).rejects.toMatchObject({ code: 'unauthorized', message: expect.stringContaining(guidance) })
    expect(bootstrap.isLocal.value).toBe(false)
    expect(session.expired.value).toBe(true)
    fetcher.mockResolvedValueOnce({ data: { version: '1' } })
    await bootstrap.load(true)
    expect(bootstrap.isLocal.value).toBe(true)
  })

  it('does not expire a valid session on a forbidden operation', async () => {
    const session = createApiSession()
    const api = createApiClient(vi.fn().mockRejectedValue({ status: 403, data: { error: { code: 'unauthorized', message: 'Different owner' } } }), session)
    await expect(api.post('/secret/consume')).rejects.toMatchObject({ message: 'Different owner' })
    expect(session.expired.value).toBe(false)
  })

  it('uses authenticated relative API requests', async () => {
    const fetcher = vi.fn().mockResolvedValue({ data: { id: 'w1' } })
    const api = createApiClient(fetcher)

    await expect(api.post<{ id: string }>('/workspaces/register', { root: '/workspace' })).resolves.toEqual({ id: 'w1' })
    expect(fetcher).toHaveBeenCalledWith('/api/v1/workspaces/register', {
      method: 'POST',
      credentials: 'same-origin',
      body: { root: '/workspace' },
    })
  })

  it('forwards explicit same-origin request headers', async () => {
    const fetcher = vi.fn().mockResolvedValue({ data: { id: 'c1' } })
    const api = createApiClient(fetcher)

    await api.post('/agent-conversations', { prompt: 'Build a hero' }, {
      headers: { 'Idempotency-Key': 'generation-1' },
    })
    expect(fetcher).toHaveBeenCalledWith('/api/v1/agent-conversations', {
      method: 'POST',
      credentials: 'same-origin',
      body: { prompt: 'Build a hero' },
      headers: { 'Idempotency-Key': 'generation-1' },
    })
  })

  it('maps field errors from the API', async () => {
    const fetcher = vi.fn().mockRejectedValue({
      data: { error: { code: 'validation', message: 'The request is invalid', fields: { root: 'Workspace is invalid' } } },
    })
    const api = createApiClient(fetcher)

    await expect(api.post('/workspaces/register', { root: '/missing' })).rejects.toMatchObject({
      code: 'validation',
      fields: { root: 'Workspace is invalid' },
    })
  })

  it('normalizes unknown transport failures', async () => {
    const fetcher = vi.fn().mockRejectedValue(new Error('socket closed'))
    const api = createApiClient(fetcher)

    await expect(api.get('/workspaces')).rejects.toMatchObject({
      code: 'unavailable',
      message: 'Could not reach the CouchFusion server.',
    })
  })

  it('accepts successful no-content mutations', async () => {
    const fetcher = vi.fn().mockResolvedValue(undefined)
    const api = createApiClient(fetcher)

    await expect(api.delete('/workspaces/w1')).resolves.toBeUndefined()
  })
})
