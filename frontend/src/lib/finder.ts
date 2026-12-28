// "Sender finden" (docs/CHANNEL_PROGRESS.md, R2): which of the box's channels the finder shows,
// and which of those can be taken into a bouquet. Pure, so it can be tested alone.
import { passes, type AccessFilter, type KindFilter, type OriginFilter } from '@/lib/channelFilters'
import { NO_PROVIDER, serviceKey } from '@/lib/serviceList'
import type { ChannelInfo } from '@/api/types'

export interface FinderFilters {
  search: string
  kind: KindFilter
  origin: OriginFilter
  access: AccessFilter
  quality: '' | 'sd' | 'hd' | 'uhd'
  /** Empfang: a satellite key ("192", "-50"), "T" (antenna) or "C" (cable); "" for all. */
  reception: string
  /** A provider name, "" for all, or NO_PROVIDER. */
  provider: string
  /** Neu seit dem Suchlauf. */
  onlyNew: boolean
  /** In keinem Bouquet. */
  onlyUnused: boolean
}

export const noFinderFilters = (): FinderFilters => ({
  search: '',
  kind: 'all',
  origin: 'all',
  access: 'all',
  quality: '',
  reception: '',
  provider: '',
  onlyNew: false,
  onlyUnused: false,
})

/** What the filters leave of the list; every filter but `skip` (used for the provider choices). */
export function findChannels(all: ChannelInfo[], f: FinderFilters, locale: string, skip: 'provider' | '' = ''): ChannelInfo[] {
  const q = f.search.trim().toLocaleLowerCase(locale)
  // Reception and provider describe the box's own channels; their controls are
  // hidden for IPTV, so they must not filter there either (review finding F-036).
  const tuner = f.origin !== 'iptv'
  return all.filter(
    (c) =>
      passes(c, f.kind, f.origin, f.access) &&
      (!f.quality || c.quality === f.quality) &&
      (!tuner || !f.reception || c.satellite === f.reception) &&
      (skip === 'provider' || !tuner || !f.provider || (f.provider === NO_PROVIDER ? !c.provider : providerKey(c.provider ?? '') === f.provider)) &&
      (!f.onlyNew || !!c.new) &&
      (!f.onlyUnused || c.bouquets.length === 0) &&
      (!q || c.name.toLocaleLowerCase(locale).includes(q) || (c.provider ?? '').toLocaleLowerCase(locale).includes(q)),
  )
}

/**
 * Providers are spelled several ways in the box's list ("Digital+", "DIGITAL+", "Digital +"; "Cyfrowy Polsat S.A.",
 * "S. A."): one provider here is one spelling without case, spaces and dots. The filter holds this key.
 */
export const providerKey = (p: string) => p.toLocaleLowerCase().replace(/[\s.]/g, '')

/** The channels as the finder lists them: names that start with a letter or a digit first, symbols ("!ARABIA", "#VAMOS") last. */
export function symbolsLast<T extends { name: string }>(list: T[]): T[] {
  const plain = (c: T) => /^[\p{L}\p{N}]/u.test(c.name)
  return [...list.filter(plain), ...list.filter((c) => !plain(c))]
}

/** The providers among the channels that pass every other filter, with a count each. */
export function finderProviders(all: ChannelInfo[], f: FinderFilters, locale: string): { key: string; name: string; count: number }[] {
  const byKey = new Map<string, { spellings: Map<string, number>; count: number }>()
  for (const c of findChannels(all, f, locale, 'provider')) {
    if (c.stream) continue
    const p = c.provider ?? ''
    const key = providerKey(p)
    const e = byKey.get(key) ?? { spellings: new Map<string, number>(), count: 0 }
    e.count++
    e.spellings.set(p, (e.spellings.get(p) ?? 0) + 1)
    byKey.set(key, e)
  }
  // The name shown is the spelling most channels use.
  const list = [...byKey.entries()]
    .map(([key, e]) => ({ key, count: e.count, name: [...e.spellings.entries()].sort((a, b) => b[1] - a[1])[0][0] }))
    .sort((a, b) => a.name.localeCompare(b.name, locale))
  // The provider that is chosen stays in the choices even when the other filters
  // leave none of its channels, with a count of 0: a select that holds a value
  // it does not list looks unfiltered while it empties the list (review W21).
  const chosen = f.provider
  if (chosen && f.origin !== 'iptv' && !list.some((p) => (p.key || NO_PROVIDER) === chosen)) {
    const key = chosen === NO_PROVIDER ? '' : chosen
    const known = all.find((c) => !c.stream && providerKey(c.provider ?? '') === key)
    list.push({ key, count: 0, name: known?.provider ?? '' })
  }
  return list
}

/** A channel of the box's own list that a bouquet can take: not an internet entry, not gone. */
export const takeable = (c: ChannelInfo) => !c.stream && !c.gone

/** The channels of the picked ones that can go into a bouquet of this kind, and the ones that cannot (by name). */
export function splitForBouquet(picked: ChannelInfo[], kind: 'tv' | 'radio'): { fit: ChannelInfo[]; other: ChannelInfo[] } {
  const fit: ChannelInfo[] = []
  const other: ChannelInfo[] = []
  for (const c of picked) (c.kind === kind ? fit : other).push(c)
  return { fit, other }
}

/** The entries of a bouquet plus the new services at its end; a service the bouquet already holds is skipped. */
export function appendServices<E extends { ref: string; marker?: boolean }>(
  entries: E[],
  fit: ChannelInfo[],
): { entries: (E | { ref: string; name: string })[]; added: number; already: number } {
  const have = new Set(entries.filter((e) => !e.marker && e.ref).map((e) => serviceKey(e.ref)))
  const out: (E | { ref: string; name: string })[] = [...entries]
  let added = 0
  let already = 0
  for (const c of fit) {
    const k = serviceKey(c.ref)
    if (have.has(k)) {
      already++
      continue
    }
    have.add(k)
    out.push({ ref: c.ref, name: c.name })
    added++
  }
  return { entries: out, added, already }
}
