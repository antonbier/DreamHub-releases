// Helpers of the IPTV Channels screen (docs/archive/IPTV_PLAN.md, "Channels: the
// browsing screen"): sorting and the A–Z strip, the choice between tiles and
// list, and the arithmetic of the windowed list. Framework-free so it can be
// tested on its own.

export type ViewMode = 'tiles' | 'list'

// The three views of the page (docs/IPTV_REWORK.md §2); "programme" is the
// time grid and has no windowed list of its own.
export type ViewChoice = ViewMode | 'programme'
export const VIEW_CHOICES: ViewChoice[] = ['list', 'tiles', 'programme']
export const isViewChoice = (v: unknown): v is ViewChoice => v === 'list' || v === 'tiles' || v === 'programme'

// A source or group with more channels than this does not get a programme
// grid: it says to put the ones watched in a folder.
export const PROGRAMME_MAX = 200

// What the Programme view does for the channels in view: a folder always has
// its grid, a source or a group up to PROGRAMME_MAX channels ("channels"), a
// larger one — and "All", a search across sources, "For you" — says to make a
// folder ("big"); a source with nothing in it has nothing to show ("none").
export function programmeFor(scope: 'foryou' | 'all' | 'fav' | 'hidden' | 'source', folder: boolean, count: number): 'folder' | 'channels' | 'big' | 'none' {
  if (scope === 'fav') return folder ? 'folder' : 'big'
  if (scope === 'source') return count > PROGRAMME_MAX ? 'big' : count > 0 ? 'channels' : 'none'
  return 'big'
}

// Fixed line heights (px) of the windowed list; every line of a mode is as high.
export const LIST_LINE = 56
export const TILE_LINE = 192
export const TILE_MIN_WIDTH = 168
export const GAP = 12

// Tiles are the default; the choice of a person (kept on the device) wins.
export function effectiveMode(chosen: ViewMode | null): ViewMode {
  return chosen ?? 'tiles'
}

// A name as it sorts: without case and accents, so "Äpfel" sits with "A".
export function sortKey(name: string): string {
  return name
    .normalize('NFD')
    .replace(/\p{M}+/gu, '')
    .toLocaleLowerCase()
    .trim()
}

// The A–Z strip's letter of a name; everything that does not start with a
// Latin letter (digits, symbols, other scripts) is "#".
export function letterOf(name: string): string {
  const c = sortKey(name).charAt(0).toUpperCase()
  return c >= 'A' && c <= 'Z' ? c : '#'
}

const collator = new Intl.Collator(undefined, { numeric: true, sensitivity: 'base' })

// Channels by name, "#" ones (digits and symbols) first, as the strip shows them.
export function compareNames(a: string, b: string): number {
  const la = letterOf(a)
  const lb = letterOf(b)
  if (la !== lb) return la === '#' ? -1 : lb === '#' ? 1 : la < lb ? -1 : 1
  return collator.compare(sortKey(a), sortKey(b))
}

// The A–Z strip is not worth its room for a short list.
export const STRIP_MIN = 20

// The letters the strip shows: "#" for digits and symbols, A to Z, and any
// other first letter the list has; those the list has nothing for are
// greyed, not left out, so the strip does not change under a finger.
export function stripLetters(present: Iterable<string>): { letter: string; has: boolean }[] {
  const have = new Set(present)
  const base = ['#', ...'ABCDEFGHIJKLMNOPQRSTUVWXYZ']
  const extra = [...have].filter((l) => !base.includes(l)).sort()
  return [...base, ...extra].map((letter) => ({ letter, has: have.has(letter) }))
}

// The letter under a pointer on a strip of n equal cells, top to bottom.
export function letterAt(y: number, top: number, height: number, n: number): number {
  if (n <= 0 || height <= 0) return -1
  return Math.min(n - 1, Math.max(0, Math.floor(((y - top) / height) * n)))
}

// The nearest letter at or after index i that the list has; the one before when none follows.
export function nearestLetter(letters: { letter: string; has: boolean }[], i: number): string | undefined {
  for (let k = i; k < letters.length; k++) if (letters[k].has) return letters[k].letter
  for (let k = Math.min(i, letters.length) - 1; k >= 0; k--) if (letters[k].has) return letters[k].letter
  return undefined
}

// The first index of each letter in a list already in name order.
export function letterStarts(names: string[]): Map<string, number> {
  const m = new Map<string, number>()
  names.forEach((n, i) => {
    const l = letterOf(n)
    if (!m.has(l)) m.set(l, i)
  })
  return m
}

// How well a name fits a search: 0 starts with it, 1 has a word starting with
// it, 2 contains it, -1 does not match. Lower is better.
export function matchRank(name: string, query: string): number {
  const q = sortKey(query)
  if (q === '') return 0
  const n = sortKey(name)
  if (n.startsWith(q)) return 0
  if (n.includes(' ' + q) || n.includes('|' + q) || n.includes('-' + q)) return 1
  return n.includes(q) ? 2 : -1
}

// Columns of tiles that fit a width.
export function columnsFor(width: number): number {
  return Math.max(1, Math.floor((width + GAP) / (TILE_MIN_WIDTH + GAP)))
}

// The lines to render: those in view plus a few above and below.
export function windowRange(scrollTop: number, viewport: number, lineHeight: number, lines: number, overscan = 3): { start: number; end: number } {
  if (lines <= 0 || lineHeight <= 0) return { start: 0, end: 0 }
  const first = Math.floor(Math.max(0, scrollTop) / lineHeight)
  const last = Math.ceil((Math.max(0, scrollTop) + Math.max(viewport, lineHeight)) / lineHeight)
  return { start: Math.max(0, Math.min(first, lines) - overscan), end: Math.min(lines, last + overscan) }
}

// Where to scroll so that a line is fully in view (unchanged if it already is).
export function scrollFor(line: number, lineHeight: number, scrollTop: number, viewport: number): number {
  const top = line * lineHeight
  const bottom = top + lineHeight
  if (top < scrollTop) return top
  if (bottom > scrollTop + viewport) return bottom - viewport
  return scrollTop
}

// The index an arrow key moves to; null when the key does nothing here.
export function moveCursor(key: string, at: number, count: number, cols: number, rtl: boolean, page = 1): number | null {
  if (count <= 0) return null
  const clamp = (i: number) => Math.min(count - 1, Math.max(0, i))
  switch (key) {
    case 'ArrowDown':
      return clamp(at + cols)
    case 'ArrowUp':
      return clamp(at - cols)
    case 'ArrowRight':
      return cols === 1 ? null : clamp(at + (rtl ? -1 : 1))
    case 'ArrowLeft':
      return cols === 1 ? null : clamp(at + (rtl ? 1 : -1))
    case 'PageDown':
      return clamp(at + cols * page)
    case 'PageUp':
      return clamp(at - cols * page)
    case 'Home':
      return 0
    case 'End':
      return count - 1
    default:
      return null
  }
}

// --- favourites, folders, hiding, language ------------------------------------------

// A channel as the profile's own lists name it: its provider and its identity there.
export function channelKey(provider: string, channel: string): string {
  return `${provider}\u0001${channel}`
}

// The identity a migrated favourite has until the screen sees the channel: only its name.
export const nameRef = (name: string): string => `name:${name}`

const LANGUAGE_WORDS: Record<string, string[]> = {
  de: ['de', 'deu', 'ger', 'germany', 'deutschland', 'deutsch', 'german', 'at', 'aut', 'austria', 'österreich', 'oesterreich', 'ch', 'swiss', 'schweiz'],
  it: ['it', 'ita', 'italy', 'italia', 'italiano', 'italian'],
  en: ['en', 'eng', 'uk', 'gb', 'us', 'usa', 'english', 'british', 'america'],
}

// 0 when a group's name says it is in the language (as "DE | News" or
// "Deutschland" do), 1 otherwise. Groups are named as the provider names them,
// so this only reads the words in the name.
export function languageRank(group: string, lang: string): 0 | 1 {
  const words = LANGUAGE_WORDS[lang.slice(0, 2).toLowerCase()]
  if (!words) return 1
  const tokens = group.toLocaleLowerCase().split(/[^\p{L}\p{N}]+/u)
  return tokens.some((t) => words.includes(t)) ? 0 : 1
}

// Groups in the language of the person first, each part by name.
export function sortGroups<T extends { name: string }>(groups: T[], lang: string, locale: string): T[] {
  return [...groups].sort((a, b) => languageRank(a.name, lang) - languageRank(b.name, lang) || a.name.toLowerCase().localeCompare(b.name.toLowerCase(), locale))
}

export interface FolderSection<T> {
  id: number // 0 is "No folder"
  name: string | null // null for "No folder": the screen names it
  items: T[]
}

// Favourites by folder: "No folder" first (only when it holds something), then
// every folder in its order, empty ones too (they are where a channel is dropped).
export function sectionsOf<T>(folders: { id: number; name: string }[], items: { folderId: number; item: T }[]): FolderSection<T>[] {
  const out: FolderSection<T>[] = []
  const loose = items.filter((i) => i.folderId === 0 || !folders.some((f) => f.id === i.folderId)).map((i) => i.item)
  if (loose.length > 0) out.push({ id: 0, name: null, items: loose })
  for (const f of folders) out.push({ id: f.id, name: f.name, items: items.filter((i) => i.folderId === f.id).map((i) => i.item) })
  return out
}

// --- the same channel from several sources -------------------------------------------

// The groups the backend names (GET /netcast/channels/same): channels that are
// in more than one source. Indexed by the channel's key; a channel in no group
// is alone.
export interface SameIndex {
  group: Map<string, number>
  size: number[]
}

export function buildSame(groups: { provider: string; channel: string }[][]): SameIndex {
  const group = new Map<string, number>()
  const size: number[] = []
  groups.forEach((g, i) => {
    size.push(g.length)
    for (const m of g) group.set(channelKey(m.provider, m.channel), i)
  })
  return { group, size }
}

// Each group once, at the place of its first member; a row of no group stays.
export function dedupeSame<T>(rows: T[], keyOf: (r: T) => string[], same: SameIndex | null): T[] {
  if (!same || same.size.length === 0) return rows
  const seen = new Set<number>()
  return rows.filter((r) => {
    const g = groupOf(keyOf(r), same)
    if (g === undefined) return true
    if (seen.has(g)) return false
    seen.add(g)
    return true
  })
}

// "From n sources": 1 for a channel that is in one source only.
export function fromCount<T>(row: T, keyOf: (r: T) => string[], same: SameIndex | null): number {
  const g = same ? groupOf(keyOf(row), same) : undefined
  return g === undefined || !same ? 1 : same.size[g]
}

function groupOf(keys: string[], same: SameIndex): number | undefined {
  for (const k of keys) {
    const g = same.group.get(k)
    if (g !== undefined) return g
  }
  return undefined
}

// --- order by channel number ----------------------------------------------------------

// The channels with a number first, in number order, the others after them in
// the order they had (the list's own order, for a channel with no number).
export function byChannelNumber<T>(items: T[], numberOf: (i: T) => number | undefined): T[] {
  const withIndex = items.map((item, i) => ({ item, i, n: numberOf(item) ?? 0 }))
  return withIndex.sort((a, b) => (a.n > 0 ? (b.n > 0 ? a.n - b.n || a.i - b.i : -1) : b.n > 0 ? 1 : a.i - b.i)).map((x) => x.item)
}
