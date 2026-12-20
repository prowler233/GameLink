import { afterEach, describe, expect, it, vi } from 'vitest'
import { api, ApiError, mergeMessages } from './api'
import type { Message } from './types'

afterEach(() => vi.unstubAllGlobals())
describe('HTTP boundary', () => {
  it('sends JSON with cookies and accepts no-content', async () => {
    const fetch = vi.fn().mockResolvedValue(new Response(null, { status: 204 })); vi.stubGlobal('fetch', fetch)
    await expect(api('/rooms/id/ready', 'PUT', { ready: false })).resolves.toBeUndefined()
    expect(fetch).toHaveBeenCalledWith('/api/v1/rooms/id/ready', expect.objectContaining({ credentials: 'include', body: '{"ready":false}' }))
  })
  it('retains structured API errors', async () => {
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response(JSON.stringify({ error: { code: 'conflict', message: '房间人数已满' } }), { status: 409 })))
    await expect(api('/rooms/id/join', 'POST')).rejects.toMatchObject({ status: 409, code: 'conflict', message: '房间人数已满' })
  })
  it('handles transport and malformed responses', async () => {
    vi.stubGlobal('fetch', vi.fn().mockRejectedValue(new TypeError('offline')))
    await expect(api('/games')).rejects.toBeInstanceOf(ApiError)
    vi.stubGlobal('fetch', vi.fn().mockResolvedValue(new Response('<html>', { status: 502 })))
    await expect(api('/games')).rejects.toMatchObject({ code: 'invalid_response' })
  })
})
it('deduplicates ACK/history/redelivery and orders live frames', () => {
  const msg = (id: number) => ({ id, content: `message-${id}` }) as Message
  expect(mergeMessages([msg(3), msg(1)], [msg(2), msg(3), msg(1)])).toEqual([msg(1), msg(2), msg(3)])
})
