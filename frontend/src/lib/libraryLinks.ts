// Where the pages of the library hub live (docs/PLAN_LIBRARY.md). The old
// addresses `/plex` and `/jellyfin` redirect to the library itself.
import type { RouteLocationRaw } from 'vue-router'

export const LIBRARY_PATH = '/library'

/** The film page of one item of one server. */
export function filmPath(instance: string, ref: string): string {
  return `${LIBRARY_PATH}/film/${encodeURIComponent(instance)}/${encodeURIComponent(ref)}`
}

/** The series page of one series of one server; `episode` opens it on that episode's season. */
export function seriesPath(instance: string, ref: string): string {
  return `${LIBRARY_PATH}/series/${encodeURIComponent(instance)}/${encodeURIComponent(ref)}`
}

/** The recordings of a box are entries of the library; their instance id starts with this. */
export const BOX_PREFIX = 'box-'

/** Whether an instance id names a box's recordings and not a server. */
export function isBoxInstance(instance: string): boolean {
  return instance.startsWith(BOX_PREFIX)
}

/** The page of a recognised title of the box's recordings. */
export function boxPath(ref: string, boxId?: string): string {
  // A box that is not the selected one is named in the address (?box=), so the page asks that box's entries.
  return `${LIBRARY_PATH}/box/${encodeURIComponent(ref)}${boxId ? `?box=${encodeURIComponent(boxId)}` : ''}`
}

/**
 * Where a card of the library opens: a film's page, a series' page; a
 * title of the box's recordings opens its own page (U1), not the folder.
 */
export function itemTarget(
  kind: 'plex' | 'jellyfin' | 'emby' | undefined,
  instance: string,
  ref: string,
  type: 'film' | 'series',
  boxFolder?: string,
  boxId?: string,
): RouteLocationRaw {
  void kind
  void boxFolder
  if (isBoxInstance(instance)) return boxPath(ref, boxId)
  return type === 'film' ? filmPath(instance, ref) : seriesPath(instance, ref)
}

/**
 * What the watchlist's button needs from what enrichment knows about a title seen
 * outside the library (the guide, a recommendation): film or series, name, year and
 * the TMDB number, so the entry joins a server's copy as soon as one has it.
 */
export function rememberProps(info: { kind: 'movie' | 'tv'; title: string; year?: number; id: number }): {
  kind: 'film' | 'series'
  title: string
  year?: number
  ids: string[]
} {
  return { kind: info.kind === 'movie' ? 'film' : 'series', title: info.title, year: info.year, ids: info.id ? [`tmdb:${info.id}`] : [] }
}
