// The two filters of the channel list (docs/PLAN_CHANNEL_LIST.md, section 3):
// Kind (all, TV, radio) and Origin (all, tuner, IPTV). They replace the old
// exclusive IPTV / Radio / TV switch and combine.
import type { LocationQuery } from 'vue-router'

export type KindFilter = 'all' | 'tv' | 'radio'
export type OriginFilter = 'all' | 'tuner' | 'iptv'

/** Free or pay (encrypted). An internet entry is free: it has no card to ask for. */
export type AccessFilter = 'all' | 'free' | 'pay'

export interface Filtered {
  kind: 'tv' | 'radio'
  stream?: 'iptv' | 'netcast'
  pay?: boolean
}

/** Whether an entry passes the filters (access only where the caller has the third filter). */
export function passes(c: Filtered, kind: KindFilter, origin: OriginFilter, access: AccessFilter = 'all'): boolean {
  if (kind !== 'all' && c.kind !== kind) return false
  if (access === 'pay' && !c.pay) return false
  if (access === 'free' && c.pay) return false
  if (origin === 'tuner') return !c.stream
  if (origin === 'iptv') return !!c.stream
  return true
}

/**
 * The filters an address asks for. The old link `?kind=iptv` (one exclusive
 * switch) means "IPTV, of any kind"; `?kind=tv` and `?kind=radio` meant the
 * box's own lists, so they mean the tuner's TV or radio. The new links say
 * `kind` (all, tv, radio) and `origin` (all, tuner, iptv) separately.
 */
export function filtersFromQuery(query: LocationQuery): { kind: KindFilter; origin: OriginFilter } {
  const k = typeof query.kind === 'string' ? query.kind : ''
  const o = typeof query.origin === 'string' ? query.origin : ''
  if (k === 'iptv') return { kind: 'all', origin: 'iptv' }
  const kind: KindFilter = k === 'tv' || k === 'radio' ? k : 'all'
  if (o === 'all' || o === 'tuner' || o === 'iptv') return { kind, origin: o }
  return { kind, origin: kind === 'all' ? 'all' : 'tuner' }
}
