// Helpers of the sources on the IPTV page (docs/IPTV_REWORK.md §1, §5): which
// source is TV and which radio, Netcast as one row, how a source's state reads,
// and the settings a person makes in Manage sources.
import type { IptvManagedSource, IptvSourceSetting, NetcastHubSource } from '@/api/types'

export type KindChip = 'all' | 'tv' | 'radio'

// Netcast says what a source holds (`playlist_radio`, `api`, …); a playlist or
// account a person added is TV unless its name says radio. The film and series
// portals never get here (the backend leaves them out).
export function isRadio(s: Pick<NetcastHubSource, 'mediaType' | 'name' | 'kind'>): boolean {
  if (s.mediaType) return s.mediaType.includes('radio')
  return s.kind !== 'netcast' && /\bradio\b/i.test(s.name)
}

export const matchesChip = (s: Pick<NetcastHubSource, 'mediaType' | 'name' | 'kind'>, chip: KindChip) => chip === 'all' || (chip === 'radio') === isRadio(s)

// A source can be opened now ('ready'), or its list is fetched from its own address ('fetch').
export const openable = (s: Pick<NetcastHubSource, 'state'>) => s.state === 'ready' || s.state === 'fetch'

export interface SourceSplit<T> {
  netcast: T[]
  own: T[]
}

// Netcast's sources are one row in the navigation; the ones a person added are rows of their own.
export function splitSources<T extends Pick<NetcastHubSource, 'kind'>>(list: T[]): SourceSplit<T> {
  return { netcast: list.filter((s) => s.kind === 'netcast'), own: list.filter((s) => s.kind !== 'netcast') }
}

// The state dot: ok, working (being read), or a problem with the source's answer.
export type Dot = 'ok' | 'busy' | 'problem' | 'idle'
export function dotOf(s: Pick<NetcastHubSource, 'state'>, opening: boolean, failed: boolean, read: boolean): Dot {
  if (failed) return 'problem'
  if (opening) return 'busy'
  if (!openable(s)) return 'idle'
  return read ? 'ok' : 'idle'
}

// Move a source one place up (-1) or down (1) in the order, keeping every switch.
export function moveSource<T extends { ref: string }>(list: T[], ref: string, by: -1 | 1): T[] {
  const i = list.findIndex((s) => s.ref === ref)
  const j = i + by
  if (i < 0 || j < 0 || j >= list.length) return list
  const out = [...list]
  ;[out[i], out[j]] = [out[j], out[i]]
  return out
}

export const settingOf = (s: IptvManagedSource): IptvSourceSetting => ({ ref: s.ref, ...(s.hidden ? { hidden: true } : {}), ...(s.profiles && s.profiles.length > 0 ? { profiles: s.profiles } : {}) })

// "Who sees it": true for everyone (no profile named).
export const forEveryone = (s: Pick<IptvManagedSource, 'profiles'>) => !s.profiles || s.profiles.length === 0
