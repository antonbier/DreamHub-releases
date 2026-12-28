// Titles outside the library as search results, for the search palette and the
// page of all results (docs/PLAN_LIBRARY_UX3.md, V6): one group, *Not in your
// library*, that opens the library's own search for the title.
import { api } from '@/api/client'
import type { SearchResult } from '@/api/types'

/** The group's id in the search results; its icon is the library's. */
export const DISCOVER_HUB = 'library-discover'
export const discoverIconHub = (hubId: string) => (hubId === DISCOVER_HUB ? 'library' : hubId)

/** The hubs whose rows are titles the household already has (recordings, library, media servers). */
const OWNED_HUBS = new Set(['media', 'library', 'plex', 'jellyfin'])
const norm = (v: string) => v.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().replace(/\s*\(\d{4}\)\s*$/, '').replace(/[^\p{L}\p{N}]+/gu, ' ').trim()

/** The normalised titles of rows that are already in the household's own sources. */
export function ownedTitles(rows: { hubId: string; title: string; kind?: string }[]): Set<string> {
  return new Set(rows.filter((r) => OWNED_HUBS.has(r.hubId) || r.kind === 'recording').map((r) => norm(r.title)))
}

type Say = (key: string, named?: Record<string, unknown>) => string

/**
 * Asks the request manager; an empty list when none is set up, it does not
 * answer, or nothing was found. A failure is never an error of the search.
 */
export async function discoverResults(q: string, t: Say, limit = 6, owned?: () => Set<string>): Promise<SearchResult[]> {
  const text = q.trim()
  if (text.length < 2) return []
  try {
    const r = await api.library.discover(text, 1)
    if (!r.configured || (!r.available && !r.stale)) return []
    // A title the household already has is not offered again as a catalogue hit.
    const have = owned?.() ?? new Set<string>()
    return r.items.filter((i) => !have.has(norm(i.title))).slice(0, limit).map((i) => ({
      hubId: DISCOVER_HUB,
      hubLabel: 'library.discover.title',
      title: i.title,
      subtitle: [t(i.kind === 'film' ? 'library.kind.film' : 'library.kind.series'), i.year ? String(i.year) : '', i.state === 'none' ? t('library.discover.notRequested') : t(`library.request.state.${i.state}`)].filter(Boolean).join(' · '),
      kind: i.kind,
      path: `/library?q=${encodeURIComponent(i.title)}`,
      // Asking for it opens the request's preview first (docs/archive/PLAN_SEARCH_UX.md, D5).
      actions: i.state === 'none' || i.state === 'declined' ? [{ id: 'request', params: { kind: i.kind, tmdb: i.tmdb, title: i.title } }] : undefined,
    }))
  } catch {
    return []
  }
}
