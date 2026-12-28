import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { installStaleChunkReload, isChunkLoadError, reloadOnceForStaleChunk } from './staleChunk'

describe('stale chunk reload', () => {
  beforeEach(() => sessionStorage.clear())

  it('recognises the browsers\' messages and nothing else', () => {
    expect(isChunkLoadError(new TypeError('Failed to fetch dynamically imported module: /assets/Foo-abc.js'))).toBe(true)
    expect(isChunkLoadError(new Error('error loading dynamically imported module'))).toBe(true)
    expect(isChunkLoadError(new TypeError('Importing a module script failed.'))).toBe(true)
    expect(isChunkLoadError(new Error('boom'))).toBe(false)
  })

  it('reloads once, then not again within the window', () => {
    const reload = vi.fn()
    const err = new TypeError('Failed to fetch dynamically imported module: x')
    expect(reloadOnceForStaleChunk(err, reload, 1_000_000)).toBe(true)
    expect(reloadOnceForStaleChunk(err, reload, 1_005_000)).toBe(false)
    expect(reloadOnceForStaleChunk(err, reload, 1_100_000)).toBe(true)
    expect(reload).toHaveBeenCalledTimes(2)
  })

  it('ignores other errors', () => {
    const reload = vi.fn()
    expect(reloadOnceForStaleChunk(new Error('boom'), reload)).toBe(false)
    expect(reload).not.toHaveBeenCalled()
  })

  // Report E07: the click that found the stale build must not be lost.
  it('reloads to the page that was being opened, not to the current one', () => {
    const reload = vi.fn()
    const go = vi.fn()
    const err = new TypeError('Failed to fetch dynamically imported module: x')
    expect(reloadOnceForStaleChunk(err, reload, 1_000_000, '/media?dir=%2Fa&box=b', go)).toBe(true)
    expect(go).toHaveBeenCalledWith('/media?dir=%2Fa&box=b')
    expect(reload).not.toHaveBeenCalled()
  })

  it('never goes to an address outside the app', () => {
    for (const bad of ['//evil.example/x', 'https://evil.example/', 'javascript:alert(1)', '/\\evil.example']) {
      sessionStorage.clear()
      const reload = vi.fn()
      const go = vi.fn()
      reloadOnceForStaleChunk(new TypeError('Failed to fetch dynamically imported module: x'), reload, 1_000_000, bad, go)
      expect(go).not.toHaveBeenCalled()
      expect(reload).toHaveBeenCalledTimes(1)
    }
  })

  it('the loop guard still holds with a destination', () => {
    const go = vi.fn()
    const err = new TypeError('Failed to fetch dynamically imported module: x')
    reloadOnceForStaleChunk(err, vi.fn(), 1_000_000, '/media', go)
    expect(reloadOnceForStaleChunk(err, vi.fn(), 1_005_000, '/media', go)).toBe(false)
    expect(go).toHaveBeenCalledTimes(1)
  })

  it('the router hook passes the failed target on, with the app base', () => {
    let handler: ((e: unknown, to?: { fullPath: string }) => void) | undefined
    const assign = vi.fn()
    vi.stubGlobal('location', { assign, reload: vi.fn() })
    const uninstall = installStaleChunkReload({ onError: (h) => void (handler = h), resolve: (p) => ({ href: '/app' + p }) })
    handler!(new TypeError('Failed to fetch dynamically imported module: x'), { fullPath: '/media?dir=a' })
    expect(assign).toHaveBeenCalledWith('/app/media?dir=a')
    uninstall()
    vi.unstubAllGlobals()
  })

  // Report E07, update: a missing stylesheet is reported by the browser first.
  describe('with a navigation in flight', () => {
    type H = (...a: never[]) => void
    function fakeRouter() {
      const h: { before?: (to: { fullPath: string }) => void; after?: () => void; error?: (e: unknown, to?: { fullPath: string }) => void } = {}
      return {
        h,
        router: {
          onError: (f: H) => void (h.error = f as never),
          beforeEach: (f: H) => void (h.before = f as never),
          afterEach: (f: H) => void (h.after = f as never),
          resolve: (p: string) => ({ href: p }),
        },
      }
    }
    const preloadFailure = () => {
      const ev = new Event('vite:preloadError', { cancelable: true }) as Event & { payload?: unknown }
      ev.payload = new TypeError('Unable to preload CSS for /assets/MediaHubView-x.css')
      window.dispatchEvent(ev)
      return ev
    }
    let uninstall = () => {}
    let assign: ReturnType<typeof vi.fn>
    let reload: ReturnType<typeof vi.fn>
    beforeEach(() => {
      assign = vi.fn()
      reload = vi.fn()
      vi.stubGlobal('location', { assign, reload })
    })
    afterEach(() => {
      uninstall()
      vi.unstubAllGlobals()
    })

    it('the preload report goes to the page being opened, then the router report adds no second reload', () => {
      const { h, router } = fakeRouter()
      uninstall = installStaleChunkReload(router)
      h.before!({ fullPath: '/media' })
      const ev = preloadFailure()
      expect(assign).toHaveBeenCalledWith('/media')
      expect(reload).not.toHaveBeenCalled()
      expect(ev.defaultPrevented).toBe(true)
      h.error!(new TypeError('Unable to preload CSS for /assets/x.css'), { fullPath: '/media' })
      expect(assign).toHaveBeenCalledTimes(1)
    })

    it('the router report first reaches the same page, and a later preload report does not repeat it', () => {
      const { h, router } = fakeRouter()
      uninstall = installStaleChunkReload(router)
      h.before!({ fullPath: '/media' })
      h.error!(new TypeError('Failed to fetch dynamically imported module: x'), { fullPath: '/media' })
      preloadFailure()
      expect(assign).toHaveBeenCalledTimes(1)
      expect(assign).toHaveBeenCalledWith('/media')
    })

    it('a preload failure with no navigation in flight reloads the current page, once', () => {
      const { h, router } = fakeRouter()
      uninstall = installStaleChunkReload(router)
      h.before!({ fullPath: '/media' })
      h.after!()
      preloadFailure()
      preloadFailure()
      expect(assign).not.toHaveBeenCalled()
      expect(reload).toHaveBeenCalledTimes(1)
    })
  })
})
