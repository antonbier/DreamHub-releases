// The library's list (`GET /api/v1/library/items`): one page at a time, the
// next one only when asked for ("Show more"). Only the pages that were asked
// for are ever held, so a 100 000-title library costs one page of memory and
// of DOM until the person scrolls on. A newer question (another tab, filter or
// search) makes an older answer that arrives late be dropped.
import { ref } from 'vue'
import { api } from '@/api/client'
import type { LibraryItemQuery, LibraryPage, LibraryRow } from '@/api/types'
import type { LibraryExtraFilters } from '@/lib/libraryFilters'

export const LIBRARY_PAGE_SIZE = 60

/** `watchlist` and `requests` are not pages of the index: their components read their own lists. */
export type LibraryTab = 'all' | 'films' | 'series' | 'watchlist' | 'requests'
export type LibrarySort = 'title' | 'added' | 'year' | 'rating'
export type LibraryWatched = 'all' | 'unwatched' | 'started' | 'watched'

export interface LibraryFilters {
  tab: LibraryTab
  instance: string
  sort: LibrarySort
  watched: LibraryWatched
  q: string
  /** Only titles present on more than one server. */
  multi?: boolean
  /** The Mediathek's genre, place, age, runtime, rating, added and year filters. */
  extra?: LibraryExtraFilters
}

/** What the list showed when the person opened a title, so Back can put it as it was. */
export interface LibraryViewSnapshot {
  filters: LibraryFilters
  rows: LibraryRow[]
  total: number
  next?: string
  meta: LibraryPage['meta']
  scrollTop: number
  at: number
}
let savedView: LibraryViewSnapshot | null = null
const SNAPSHOT_MS = 10 * 60 * 1000

export function saveLibraryView(v: LibraryViewSnapshot | null) {
  savedView = v
}
/** The saved view once (it is forgotten), when it is young enough. */
export function takeLibraryView(now = Date.now()): LibraryViewSnapshot | null {
  const v = savedView
  savedView = null
  return v && now - v.at < SNAPSHOT_MS ? v : null
}

export function useLibraryGrid() {
  const rows = ref<LibraryRow[]>([])
  const total = ref(0)
  const next = ref<string | undefined>()
  const meta = ref<LibraryPage['meta']>([])
  const loading = ref(false)
  const failed = ref(false)
  const hidden = ref(0)
  let generation = 0
  let last: LibraryFilters | null = null

  function query(f: LibraryFilters, after?: string): LibraryItemQuery {
    return {
      tab: f.tab === 'all' || f.tab === 'watchlist' || f.tab === 'requests' ? undefined : f.tab,
      instance: f.instance,
      sort: f.sort === 'title' ? undefined : f.sort,
      watched: f.watched === 'all' ? undefined : f.watched,
      q: f.q.trim() || undefined,
      multi: f.multi ? '1' : undefined,
      genres: f.extra?.genres.length ? f.extra.genres.join(',') : undefined,
      places: f.extra?.places.length ? f.extra.places.join(',') : undefined,
      ages: f.extra?.ages.length ? f.extra.ages.join(',') : undefined,
      runtimes: f.extra?.runtimes.length ? f.extra.runtimes.join(',') : undefined,
      ratingMin: f.extra?.ratingMin || undefined,
      added: f.extra?.added || undefined,
      yearFrom: f.extra?.yearFrom || undefined,
      yearTo: f.extra?.yearTo || undefined,
      after,
      limit: LIBRARY_PAGE_SIZE,
    }
  }

  async function fetchPage(f: LibraryFilters, after?: string): Promise<void> {
    const mine = ++generation
    loading.value = true
    try {
      const page = await api.library.items(query(f, after))
      if (mine !== generation) return
      rows.value = after ? rows.value.concat(page.items) : page.items
      total.value = page.total
      if (!after) hidden.value = page.hidden ?? 0
      next.value = page.next
      meta.value = page.meta
      failed.value = false
    } catch {
      if (mine !== generation) return
      failed.value = true
      if (!after) {
        rows.value = []
        total.value = 0
        next.value = undefined
      }
    } finally {
      if (mine === generation) loading.value = false
    }
  }

  /** The first page for these filters; whatever was shown before goes. */
  function load(f: LibraryFilters): Promise<void> {
    last = { ...f }
    return fetchPage(last)
  }

  /** Put a saved list back without asking the server. */
  function restore(v: LibraryViewSnapshot) {
    last = { ...v.filters }
    rows.value = v.rows
    total.value = v.total
    next.value = v.next
    meta.value = v.meta
    failed.value = false
  }

  /** The page after the last one shown, for the same filters. */
  function more(): Promise<void> {
    if (!last || !next.value || loading.value) return Promise.resolve()
    return fetchPage(last, next.value)
  }

  return { rows, total, next, meta, loading, failed, hidden, load, more, restore }
}
