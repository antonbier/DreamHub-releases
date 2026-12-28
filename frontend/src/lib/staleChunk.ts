// A tab left open across an update still points at script files the new
// version no longer has: opening the next page then fails without a word.
// The fix is a reload, once — the guard keeps a box that really is broken
// from reloading in a loop.
const KEY = 'dreamhub.staleChunkReload'
const WINDOW_MS = 30_000

export function isChunkLoadError(err: unknown): boolean {
  const msg = err instanceof Error ? err.message : String(err ?? '')
  return /dynamically imported module|importing a module script failed|error loading dynamically imported|Unable to preload CSS/i.test(msg)
}

// Only a path inside this app may become the address to reload to.
function safeDestination(href: string | undefined): string | undefined {
  return href && href.startsWith('/') && !href.startsWith('//') && !href.includes('\\') ? href : undefined
}

// Returns true when it started a reload. With `to` (where the failed
// navigation was headed) the reload lands there, so the click that found the
// stale build is not lost; the route guards run again on the new build.
export function reloadOnceForStaleChunk(err: unknown, reload: () => void = () => window.location.reload(), now = Date.now(), to?: string, go: (dest: string) => void = (d) => window.location.assign(d)): boolean {
  if (!isChunkLoadError(err)) return false
  try {
    const last = Number(sessionStorage.getItem(KEY) ?? 0)
    if (now - last < WINDOW_MS) return false
    sessionStorage.setItem(KEY, String(now))
  } catch {
    return false
  }
  const dest = safeDestination(to)
  if (dest) go(dest)
  else reload()
  return true
}

type Destination = { fullPath: string }
type Hook<A extends unknown[]> = (h: (...a: A) => void) => unknown
export function installStaleChunkReload(router: {
  onError: Hook<[unknown, Destination?]>
  resolve?: (to: string) => { href: string }
  beforeEach?: Hook<[Destination]>
  afterEach?: Hook<[]>
}) {
  const hrefOf = (to: Destination) => router.resolve?.(to.fullPath).href ?? to.fullPath
  // Where the navigation in flight is headed. A missing stylesheet or script
  // may be reported by the browser (`vite:preloadError`) before the router
  // reports the failed navigation; that first report would otherwise start
  // the one reload allowed per 30 s with no destination, and the reload would
  // land on the page being left (report E07).
  let pending: string | undefined
  router.beforeEach?.((to) => void (pending = hrefOf(to)))
  router.afterEach?.(() => void (pending = undefined))
  router.onError((e, to) => {
    const dest = to ? hrefOf(to) : pending
    pending = undefined
    void reloadOnceForStaleChunk(e, undefined, Date.now(), dest)
  })
  const onPreloadError = (ev: Event) => {
    const err = (ev as Event & { payload?: unknown }).payload ?? new Error('dynamically imported module')
    if (reloadOnceForStaleChunk(err, undefined, Date.now(), pending)) ev.preventDefault()
  }
  window.addEventListener('vite:preloadError', onPreloadError)
  return () => window.removeEventListener('vite:preloadError', onPreloadError)
}
