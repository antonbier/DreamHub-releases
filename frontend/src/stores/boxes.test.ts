import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { createPinia, setActivePinia } from 'pinia'

const list = vi.hoisted(() => vi.fn())
const replace = vi.hoisted(() => vi.fn())
vi.mock('@/api/client', () => ({
  api: { boxes: { list } },
  // Same argument order as the real class (api/client.ts).
  ApiError: class ApiError extends Error {
    constructor(
      public status: number,
      public code: string,
      message = '',
    ) {
      super(message)
    }
  },
}))
vi.mock('@/lib/box', () => ({
  activeBoxId: 'A',
  boxUrl: vi.fn(),
  pathWithoutBox: () => '/',
  rememberBox: vi.fn(),
}))

import { useBoxesStore } from './boxes'

const reply = (online: boolean, def = 'A') => ({ default: def, boxes: [{ id: 'A', allowed: true, online }] })

function deferred<T>() {
  let resolve!: (v: T) => void
  let reject!: (e: unknown) => void
  const promise = new Promise<T>((res, rej) => {
    resolve = res
    reject = rej
  })
  return { promise, resolve, reject }
}

describe('boxes store: the newest read wins', () => {
  beforeEach(() => {
    setActivePinia(createPinia())
    list.mockReset()
    replace.mockReset()
    vi.stubGlobal('location', { replace })
  })

  afterEach(() => {
    vi.unstubAllGlobals()
  })

  it('an older refresh cannot undo a newer online result', async () => {
    const old = deferred<ReturnType<typeof reply>>()
    list.mockImplementationOnce(() => old.promise).mockResolvedValueOnce(reply(true))
    const store = useBoxesStore()
    const older = store.refresh()
    await store.refresh()
    expect(store.active?.online).toBe(true)
    old.resolve(reply(false))
    await older
    expect(store.active?.online).toBe(true)
  })

  it('an older initial load cannot overwrite a newer refresh, yet marks the store loaded', async () => {
    const old = deferred<ReturnType<typeof reply>>()
    list.mockImplementationOnce(() => old.promise).mockResolvedValueOnce(reply(true, 'B'))
    const store = useBoxesStore()
    const first = store.load()
    await store.refresh()
    old.resolve(reply(false, 'A'))
    await first
    expect(store.defaultId).toBe('B')
    expect(store.loaded).toBe(true)
  })

  it('an older failure does not redirect away once a newer read succeeded', async () => {
    const { ApiError } = await import('@/api/client')
    const old = deferred<never>()
    list.mockImplementationOnce(() => old.promise).mockResolvedValueOnce(reply(true))
    const store = useBoxesStore()
    const first = store.load()
    await store.refresh()
    const err = new ApiError(404, 'box_not_found', 'gone')
    old.reject(err)
    await first
    expect(store.active?.online).toBe(true)
    expect(replace).not.toHaveBeenCalled()
  })

  it('the latest failure still redirects away from a box that is gone', async () => {
    const { ApiError } = await import('@/api/client')
    const err = new ApiError(404, 'box_not_found', 'gone')
    list.mockRejectedValueOnce(err)
    const store = useBoxesStore()
    await store.load()
    expect(replace).toHaveBeenCalledWith('/')
    expect(store.loaded).toBe(true)
  })

  it('a failed refresh keeps the last known boxes', async () => {
    list.mockResolvedValueOnce(reply(true)).mockRejectedValueOnce(new Error('offline'))
    const store = useBoxesStore()
    await store.refresh()
    await store.refresh()
    expect(store.active?.online).toBe(true)
  })

  describe('wake watching', () => {
    beforeEach(() => {
      vi.useFakeTimers()
    })
    afterEach(() => {
      vi.useRealTimers()
    })

    it('asking twice for one box keeps a single watcher', async () => {
      list.mockResolvedValue({ default: 'B', boxes: [{ id: 'B', allowed: true, online: false }] })
      const store = useBoxesStore()
      store.watchWake('B')
      store.watchWake('B')
      await vi.advanceTimersByTimeAsync(5000)
      expect(list).toHaveBeenCalledTimes(1)
      await vi.advanceTimersByTimeAsync(10_000)
      expect(list).toHaveBeenCalledTimes(2)
      expect(store.waking).toEqual(['B'])
      store.stopWatching()
    })

    it('stops once the box answers', async () => {
      list.mockResolvedValue({ default: 'B', boxes: [{ id: 'B', allowed: true, online: true }] })
      const store = useBoxesStore()
      store.watchWake('B')
      await vi.advanceTimersByTimeAsync(60_000)
      expect(list).toHaveBeenCalledTimes(1)
      expect(store.waking).toEqual([])
      store.watchWake('B') // may be started again afterwards
      await vi.advanceTimersByTimeAsync(5000)
      expect(list).toHaveBeenCalledTimes(2)
    })

    it('gives up after 18 tries', async () => {
      list.mockResolvedValue({ default: 'B', boxes: [{ id: 'B', allowed: true, online: false }] })
      const store = useBoxesStore()
      store.watchWake('B')
      await vi.advanceTimersByTimeAsync(600_000)
      expect(list).toHaveBeenCalledTimes(18)
      expect(store.waking).toEqual([])
    })

    it('stopWatching with a slow read in flight schedules nothing more', async () => {
      const slow = deferred<ReturnType<typeof reply>>()
      list.mockImplementationOnce(() => slow.promise)
      const store = useBoxesStore()
      store.watchWake('A')
      await vi.advanceTimersByTimeAsync(5000)
      store.stopWatching()
      slow.resolve(reply(false))
      await vi.advanceTimersByTimeAsync(120_000)
      expect(list).toHaveBeenCalledTimes(1)
      expect(store.waking).toEqual([])
    })

    // Update to the report: stop and start again while the old read is still out.
    it('a read of a stopped watcher cannot plan anything once the box is watched again', async () => {
      const slow = deferred<ReturnType<typeof reply>>()
      list.mockImplementationOnce(() => slow.promise).mockResolvedValue(reply(false))
      const store = useBoxesStore()
      store.watchWake('A')
      await vi.advanceTimersByTimeAsync(5000) // first read goes out and stays open
      expect(list).toHaveBeenCalledTimes(1)
      store.stopWatching()
      store.watchWake('A')
      slow.resolve(reply(false)) // the old read answers "offline"
      await vi.advanceTimersByTimeAsync(11_000)
      // new watcher: first read at +5 s, second at +15 s (not yet); the old run planned nothing
      expect(list).toHaveBeenCalledTimes(2)
      store.stopWatching()
    })

    it('two boxes are watched independently', async () => {
      list.mockResolvedValue({ default: 'A', boxes: [{ id: 'A', allowed: true, online: false }, { id: 'B', allowed: true, online: false }] })
      const store = useBoxesStore()
      store.watchWake('A')
      store.watchWake('B')
      await vi.advanceTimersByTimeAsync(5000)
      expect(list).toHaveBeenCalledTimes(2)
      store.stopWatching()
    })
  })
})
