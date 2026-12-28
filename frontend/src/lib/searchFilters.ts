// Filters of the full search page (docs/archive/PLAN_SEARCH_UX.md, S3, D4). A filter is
// applied by the source that can serve it; the search answers carry a source
// (hub), a kind and a title, so those are the filters that work today. The
// others are listed disabled with the reason and are never silently ignored.
import type { SearchArea } from '@/lib/searchAreas'

export type FilterArea = Exclude<SearchArea, 'all'>
export type SortKey = 'relevance' | 'title'

/** A hit of any source, in the shape the page lists. */
export interface PageHit {
  key: string
  area: FilterArea
  /** The source: a hub id, or "dreamhub" for DreamHub's own parts. */
  source: string
  sourceLabel: string
  kind: string
  title: string
}

export interface FilterState {
  /** Sources chosen; empty = all. */
  sources: string[]
  kinds: string[]
  sort: SortKey
}

export const emptyFilter = (): FilterState => ({ sources: [], kinds: [], sort: 'relevance' })

/** What each area cannot filter yet; the label is `search.filter.<id>`, the reason `search.filter.reason.<reason>`. */
export const UNAVAILABLE: Record<FilterArea, { id: string; reason: string }[]> = {
  tv: ['time', 'status', 'channel', 'genre', 'length', 'storage'].map((id) => ({ id, reason: 'tv' })),
  library: ['genre', 'year', 'rating', 'ageRating', 'language', 'watched'].map((id) => ({ id, reason: 'library' })),
  dreamhub: [],
}

export function applyFilter<T extends PageHit>(hits: T[], f: FilterState): T[] {
  let out = hits.filter((h) => (f.sources.length === 0 || f.sources.includes(h.source)) && (f.kinds.length === 0 || f.kinds.includes(h.kind)))
  if (f.sort === 'title') out = [...out].sort((a, b) => a.title.localeCompare(b.title, undefined, { sensitivity: 'base', numeric: true }))
  return out
}

/** Values a filter can choose among, with how many hits each has. */
export function facet(hits: PageHit[], by: 'source' | 'kind'): { value: string; label: string; count: number }[] {
  const m = new Map<string, { value: string; label: string; count: number }>()
  for (const h of hits) {
    const value = by === 'source' ? h.source : h.kind
    const e = m.get(value) ?? { value, label: by === 'source' ? h.sourceLabel : value, count: 0 }
    e.count++
    m.set(value, e)
  }
  return [...m.values()]
}

export function pageSlice<T>(items: T[], page: number, size: number): T[] {
  return items.slice((page - 1) * size, page * size)
}
export const pageCount = (n: number, size: number) => Math.max(1, Math.ceil(n / size))

// ---- remembered per profile ----

export interface Stored {
  last: Partial<Record<FilterArea, FilterState>>
  saved: Partial<Record<FilterArea, FilterState>>
}
const key = (user: string | null) => `dreamhub.searchFilters.${user ?? ''}`

function clean(v: unknown): FilterState | undefined {
  if (!v || typeof v !== 'object') return undefined
  const o = v as Partial<FilterState>
  const strs = (x: unknown) => (Array.isArray(x) ? x.filter((s): s is string => typeof s === 'string') : [])
  return { sources: strs(o.sources), kinds: strs(o.kinds), sort: o.sort === 'title' ? 'title' : 'relevance' }
}

export function loadStored(user: string | null): Stored {
  const out: Stored = { last: {}, saved: {} }
  try {
    const raw = JSON.parse(localStorage.getItem(key(user)) ?? '{}')
    for (const a of ['tv', 'library', 'dreamhub'] as FilterArea[]) {
      const l = clean(raw?.last?.[a])
      const s = clean(raw?.saved?.[a])
      if (l) out.last[a] = l
      if (s) out.saved[a] = s
    }
  } catch {
    /* unreadable: start empty */
  }
  return out
}
export function saveStored(user: string | null, s: Stored) {
  try {
    localStorage.setItem(key(user), JSON.stringify(s))
  } catch {
    /* private mode: only a convenience */
  }
}
