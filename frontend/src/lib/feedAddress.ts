// The addresses a feed's URLs are written with (docs/archive/PLAN_FEEDS.md, "Addresses").
// The backend builds the files' own links the same way (hubs/stream_feedcache.go,
// baseURL); this is what the sheet shows and copies.
import type { StreamFeed } from '@/api/types'

export const FEED_FILES = ['playlist.m3u', 'epg.xml', 'epg.xml.gz'] as const

/** The address before /feeds/…: http(s)://host[:port]. `origin` is the page's own. */
export function feedBase(feed: Pick<StreamFeed, 'addressMode' | 'address'>, origin: string): string {
  if (feed.addressMode === 'own') return feed.address.startsWith('https://') ? feed.address : `http://${feed.address}`
  if (feed.addressMode === 'lan') {
    const withPort = /:\d+$/.test(feed.address) || feed.address.startsWith('[') ? feed.address : `${feed.address}:${new URL(origin).port || '80'}`
    return `http://${withPort}`
  }
  return origin
}

export function feedUrl(feed: Pick<StreamFeed, 'addressMode' | 'address' | 'key'>, file: (typeof FEED_FILES)[number], origin: string): string {
  return `${feedBase(feed, origin)}/feeds/${feed.key}/${file}`
}

/**
 * The feed as an Xtream account (docs/archive/PLAN_FEEDS.md, X2; hubs/stream_feedxtream.go):
 * the server is the same address as the files', the user the feed's number and
 * the password its key.
 */
export function xtreamLogin(feed: Pick<StreamFeed, 'addressMode' | 'address' | 'key' | 'id'>, origin: string) {
  return { server: feedBase(feed, origin), user: String(feed.id), password: feed.key }
}

/**
 * The feed as a network tuner (docs/archive/PLAN_FEEDS.md, X6; hubs/stream_feedtuner.go):
 * discover.json and lineup.json live under the feed's door.
 */
export function tunerUrl(feed: Pick<StreamFeed, 'addressMode' | 'address' | 'key'>, origin: string): string {
  return `${feedBase(feed, origin)}/feeds/${feed.key}`
}

/** The tuner on its own port: the same host as the feed's addresses, plain HTTP, no key. */
export function tunerPortUrl(feed: Pick<StreamFeed, 'addressMode' | 'address'>, origin: string, port: number): string {
  const host = new URL(feedBase(feed, origin)).hostname
  return `http://${host.includes(':') ? `[${host.replace(/^\[|\]$/g, '')}]` : host}:${port}`
}

/** The key hidden for display: the URL is a secret and stays out of screenshots. */
export function hideKey(url: string, key: string): string {
  return url.replace(key, `${key.slice(0, 4)}…`)
}

/** The host part of an own address (scheme and port removed). */
export function hostOf(address: string): string {
  try {
    return new URL(/^https?:\/\//.test(address) ? address : `http://${address}`).hostname
  } catch {
    return ''
  }
}

/**
 * True when DreamHub would answer 421 host_not_allowed for this host
 * (httpx/middleware.go: IPs, localhost, single-label and .local names always pass).
 */
export function hostNeedsAllowing(host: string, allowed: string[]): boolean {
  const h = host.toLowerCase().replace(/^\[|\]$/g, '')
  if (!h) return false
  if (/^\d{1,3}(\.\d{1,3}){3}$/.test(h) || h.includes(':') || h === 'localhost' || !h.includes('.') || h.endsWith('.local')) return false
  return !allowed.some((a) => a.trim().toLowerCase() === h)
}

export const FEED_PLAYERS = ['tivimate', 'xtream', 'kodi', 'vlc', 'plex', 'jellyfin', 'emby', 'channels', 'tvheadend'] as const
export type FeedPlayer = (typeof FEED_PLAYERS)[number]

/** The servers that take the feed as a network tuner (X6) rather than as an M3U. */
export const TUNER_PLAYERS: readonly FeedPlayer[] = ['plex', 'emby']

/** How many steps each player's guide has (locale keys feeds.guide.<player>.<n>). */
export function guideStepCount(p: FeedPlayer): number {
  return p === 'vlc' ? 2 : p === 'plex' ? 2 : 3
}
