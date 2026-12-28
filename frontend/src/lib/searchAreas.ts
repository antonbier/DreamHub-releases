// The popup's areas and the small helpers around them (docs/archive/PLAN_SEARCH_UX.md,
// S1): which tab a hit belongs to, the words to highlight, a "did you mean"
// from titles already known (never an outside call), the last searches.
import { DISCOVER_HUB } from '@/lib/discoverResults'

export type SearchArea = 'all' | 'tv' | 'library' | 'dreamhub'
export const SEARCH_AREAS: SearchArea[] = ['all', 'tv', 'library', 'dreamhub']

/** Mirrors hub.AreaOf in the backend; the request manager's group is Library. */
export function areaOfHub(hubId: string): Exclude<SearchArea, 'all'> {
  if (hubId === 'library' || hubId === 'plex' || hubId === 'jellyfin' || hubId === DISCOVER_HUB) return 'library'
  if (hubId === 'device' || hubId === 'apps' || hubId === 'automation' || hubId === 'control') return 'dreamhub'
  return 'tv'
}

/** Case and accent blind, as the backend's matching is. */
export const fold = (s: string) => s.toLowerCase().normalize('NFD').replace(/\p{M}/gu, '').replace(/ß/g, 'ss')

export const queryWords = (q: string) => fold(q).split(/\s+/).filter(Boolean)

/** Splits a text into pieces, marking those that contain a query word. */
export function highlight(text: string, q: string): { text: string; hit: boolean }[] {
  const words = queryWords(q)
  if (words.length === 0 || text === '') return [{ text, hit: false }]
  // Fold per character so offsets stay the same as in the original text.
  const marks = new Array<boolean>(text.length).fill(false)
  const chars = [...text]
  let folded = ''
  const map: number[] = []
  let pos = 0
  for (const ch of chars) {
    const f = fold(ch)
    for (let k = 0; k < f.length; k++) map.push(pos)
    folded += f
    pos += ch.length
  }
  for (const w of words) {
    for (let from = folded.indexOf(w); from >= 0; from = folded.indexOf(w, from + 1)) {
      const start = map[from]
      const end = (map[from + w.length] ?? text.length)
      for (let i = start; i < end; i++) marks[i] = true
    }
  }
  const out: { text: string; hit: boolean }[] = []
  for (let i = 0; i < text.length; i++) {
    const last = out[out.length - 1]
    if (last && last.hit === marks[i]) last.text += text[i]
    else out.push({ text: text[i], hit: marks[i] })
  }
  return out
}

export function editDistance(a: string, b: string): number {
  const prev = Array.from({ length: b.length + 1 }, (_, j) => j)
  for (let i = 1; i <= a.length; i++) {
    let diag = prev[0]
    prev[0] = i
    for (let j = 1; j <= b.length; j++) {
      const up = prev[j]
      prev[j] = Math.min(prev[j] + 1, prev[j - 1] + 1, diag + (a[i - 1] === b[j - 1] ? 0 : 1))
      diag = up
    }
  }
  return prev[b.length]
}

/**
 * The known term closest to the query, within a small distance; null when the
 * query is short, already a known term, or nothing is close. Compared per
 * word against whole terms and their words.
 */
export function didYouMean(q: string, terms: string[]): string | null {
  const query = fold(q.trim())
  if (query.length < 4) return null
  let best: string | null = null
  let bestDist = Math.min(3, Math.floor(query.length / 3) + 1)
  const seen = new Set<string>()
  for (const term of terms) {
    const full = fold(term.trim())
    if (full === '' || seen.has(full)) continue
    seen.add(full)
    if (full.includes(query)) return null // a real match exists
    // The whole title, or one of its words ("kanzlej" is close to "Die Kanzlei").
    const d = Math.min(editDistance(query, full), ...full.split(/\s+/).filter((w) => w.length >= 4).map((w) => editDistance(query, w)))
    if (d < bestDist) {
      bestDist = d
      best = term.trim()
    }
  }
  return best
}

const RECENT_KEY = 'dreamhub.search.recent'
const AREA_KEY = 'dreamhub.search.area'
const MAX_RECENT = 5

export function loadRecent(): string[] {
  try {
    const v = JSON.parse(localStorage.getItem(RECENT_KEY) ?? '[]')
    return Array.isArray(v) ? v.filter((x) => typeof x === 'string').slice(0, MAX_RECENT) : []
  } catch {
    return []
  }
}
export function rememberSearch(q: string) {
  const text = q.trim()
  if (text.length < 2) return
  const next = [text, ...loadRecent().filter((x) => fold(x) !== fold(text))].slice(0, MAX_RECENT)
  try {
    localStorage.setItem(RECENT_KEY, JSON.stringify(next))
  } catch {
    /* private mode: the list is only a convenience */
  }
}
export function loadArea(): SearchArea {
  const v = localStorage.getItem(AREA_KEY)
  return (SEARCH_AREAS as string[]).includes(v ?? '') ? (v as SearchArea) : 'all'
}
export function saveArea(a: SearchArea) {
  try {
    localStorage.setItem(AREA_KEY, a)
  } catch {
    /* ignore */
  }
}
