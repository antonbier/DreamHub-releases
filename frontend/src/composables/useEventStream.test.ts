import { afterEach, describe, expect, it, vi } from 'vitest'
import { IDLE_LIMIT_MS, openEventStream } from './useEventStream'

// A stream that sends one event, then nothing ever again — the connection
// died without either side noticing.
function silentAfterOneEvent(signal: AbortSignal) {
  const body = new ReadableStream<Uint8Array>({
    start(c) {
      c.enqueue(new TextEncoder().encode('event: hello\ndata: 1\n\n'))
      signal.addEventListener('abort', () => c.error(new DOMException('aborted', 'AbortError')))
    },
  })
  return new Response(body, { status: 200 })
}

describe('openEventStream', () => {
  afterEach(() => {
    vi.useRealTimers()
    vi.unstubAllGlobals()
  })

  it('reconnects a connection that went silent', async () => {
    vi.useFakeTimers()
    const fetchMock = vi.fn((_url: string, init: RequestInit) => Promise.resolve(silentAfterOneEvent(init.signal!)))
    vi.stubGlobal('fetch', fetchMock)
    const seen: string[] = []
    const stop = openEventStream('/api/v1/events/stream', (e) => seen.push(e.event))
    await vi.advanceTimersByTimeAsync(10)
    expect(fetchMock).toHaveBeenCalledTimes(1)
    expect(seen).toEqual(['hello'])
    await vi.advanceTimersByTimeAsync(IDLE_LIMIT_MS + 5_000)
    expect(fetchMock).toHaveBeenCalledTimes(2)
    stop()
  })

  it('stops for good when asked', async () => {
    vi.useFakeTimers()
    const fetchMock = vi.fn((_url: string, init: RequestInit) => Promise.resolve(silentAfterOneEvent(init.signal!)))
    vi.stubGlobal('fetch', fetchMock)
    const stop = openEventStream('/api/v1/events/stream', () => {})
    await vi.advanceTimersByTimeAsync(10)
    stop()
    await vi.advanceTimersByTimeAsync(IDLE_LIMIT_MS * 3)
    expect(fetchMock).toHaveBeenCalledTimes(1)
  })
})
