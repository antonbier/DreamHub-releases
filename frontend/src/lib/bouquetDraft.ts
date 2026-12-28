// Pure helpers of the bouquet draft over several bouquets (docs/PLAN_CHANNEL_LIST.md,
// B1): which entries are one channel, and what moving or copying them into
// another bouquet's draft does.

export interface DraftRow {
  key: string
  ref: string
  name: string
  marker?: boolean
  added?: boolean
  // What an internet entry is, for the badge (shown in every state).
  stream?: 'iptv' | 'netcast'
  source?: string
  vavoo?: boolean
  // What the box's files say (the pay mark, the lock); shown in every state.
  pay?: boolean
  locked?: boolean
  quality?: 'sd' | 'hd' | 'uhd'
}

/**
 * Whether two rows are one channel. A tuner channel is known by the first ten
 * fields of its reference (a bouquet may add a name after them); an internet
 * stream shares those ten fields with every other stream, so its address, the
 * eleventh field, counts too (the same rule as the backend's draftKey).
 */
export function channelKey(row: Pick<DraftRow, 'ref' | 'stream'>): string {
  const parts = row.ref.split(':')
  return parts.slice(0, row.stream ? 11 : 10).join(':').toUpperCase()
}

export interface Placed {
  rows: DraftRow[]
  /** The channels the target already had (by channelKey); they are not added again. */
  already: number
  /** The channels added. */
  added: number
  /** The keys (in the source draft) of the entries that were added. */
  addedFrom: Set<string>
}

/**
 * Puts channels at the end of a target draft. Headings are never moved or
 * copied; a channel the target already has is left out and counted.
 */
export function placeAtEnd(target: DraftRow[], moving: DraftRow[], newKey: () => string): Placed {
  const have = new Set(target.filter((r) => !r.marker).map(channelKey))
  const rows = [...target]
  let already = 0
  let added = 0
  const addedFrom = new Set<string>()
  for (const r of moving) {
    if (r.marker) continue
    if (have.has(channelKey(r))) {
      already++
      continue
    }
    have.add(channelKey(r))
    rows.push({ ...r, key: newKey(), added: true })
    added++
    addedFrom.add(r.key)
  }
  return { rows, already, added, addedFrom }
}

/** Moves the ticked rows to the start or the end, keeping their order. */
export function sendTo(rows: DraftRow[], ticked: Set<string>, where: 'start' | 'end'): DraftRow[] {
  const moving = rows.filter((r) => ticked.has(r.key))
  const rest = rows.filter((r) => !ticked.has(r.key))
  return where === 'start' ? [...moving, ...rest] : [...rest, ...moving]
}

// "Auf Platz": the ticked entries one after the other, starting at the place the
// remote would call `number` (headings are not counted). The others keep their order.
export function placeAtNumber(rows: DraftRow[], ticked: Set<string>, number: number): DraftRow[] {
  const moving = rows.filter((r) => ticked.has(r.key))
  const rest = rows.filter((r) => !ticked.has(r.key))
  const want = Math.max(1, Math.round(number))
  let seen = 0
  let at = rest.length
  for (let k = 0; k < rest.length; k++) {
    if (!rest[k].marker && ++seen === want) {
      at = k
      break
    }
  }
  return [...rest.slice(0, at), ...moving, ...rest.slice(at)]
}

// The first `limit` names and how many more there are: "ATV, ATV 2" or "ATV, ATV 2 and 3 more".
export function namesWithMore(names: string[], limit = 2): { shown: string[]; more: number } {
  return { shown: names.slice(0, limit), more: Math.max(0, names.length - limit) }
}

export type SortRule = 'az' | 'za' | 'hd' | 'tuner' | 'iptv' | 'free'

const QUALITY_RANK = { uhd: 0, hd: 1, sd: 2 } as const

// What each rule puts first (0) or last (1); ties keep the order they had
// (Array.prototype.sort is stable), so a rule can be applied after another.
function rank(r: DraftRow, rule: SortRule): number {
  switch (rule) {
    case 'hd':
      return QUALITY_RANK[r.quality ?? 'sd']
    case 'tuner':
      return r.stream ? 1 : 0
    case 'iptv':
      return r.stream ? 0 : 1
    case 'free':
      return r.pay ? 1 : 0
    default:
      return 0
  }
}

/**
 * Sorts the ticked rows among the places they hold: the places stay, the
 * rows in them change. Headings and unticked rows do not move. A to Z ignores
 * case and accents (the way a person reads a list).
 */
export function sortTicked(rows: DraftRow[], ticked: Set<string>, rule: SortRule, locale?: string): DraftRow[] {
  const collator = new Intl.Collator(locale, { sensitivity: 'base', numeric: true })
  const places = rows.flatMap((r, i) => (ticked.has(r.key) && !r.marker ? [i] : []))
  const picked = places.map((i) => rows[i])
  picked.sort((a, b) => {
    if (rule === 'az') return collator.compare(a.name, b.name)
    if (rule === 'za') return collator.compare(b.name, a.name)
    return rank(a, rule) - rank(b, rule)
  })
  const out = [...rows]
  places.forEach((at, n) => (out[at] = picked[n]))
  return out
}

/** The keys from one row to another, both ends included, in list order (shift-click). */
export function keysBetween(keys: string[], a: string, b: string): string[] {
  const i = keys.indexOf(a)
  const j = keys.indexOf(b)
  if (i < 0 || j < 0) return j >= 0 ? [keys[j]] : []
  return keys.slice(Math.min(i, j), Math.max(i, j) + 1)
}
