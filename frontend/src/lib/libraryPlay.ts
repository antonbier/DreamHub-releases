// Which way to play a film comes first (docs/PLAN_LIBRARY.md, decision 8).
// Two ways exist: *the TV* (the server's file goes to the box's own player,
// seekable, nothing is transcoded) and *the server's own web app* (the
// browser). The setting `library.sourcePreference` orders them; what a source
// cannot do is left out, never greyed into a lie.
import type { LibraryInstance } from '@/api/types'

export type SourcePreference = 'auto' | 'box_first' | 'server_first'
export type PlayWay = 'tv' | 'server'

export function normalisePreference(v: unknown): SourcePreference {
  return v === 'box_first' || v === 'server_first' ? v : 'auto'
}

/**
 * The ways this server can play an item, best first. `serverLink` is whether
 * a link into the server's own web app is known (Plex only, today).
 * `auto` and `box_first` put the TV first: a recording-grade file is local and
 * seekable there; `server_first` puts the browser first.
 */
export function playWays(instance: Pick<LibraryInstance, 'playOnBox'>, serverLink: boolean, pref: SourcePreference): PlayWay[] {
  const ways: PlayWay[] = []
  if (instance.playOnBox) ways.push('tv')
  if (serverLink) ways.push('server')
  return pref === 'server_first' ? ways.reverse() : ways
}
