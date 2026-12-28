// What the setup assistant's first page shows: DreamHub's abilities as a few
// tasks a household has (not as a list of hubs), each with the state of the
// hubs behind it on THIS box. Nothing is invented: a task whose pages are not
// in the navigation says "not on this box", one waiting for a key or an
// address says "not set up yet".
import type { NavItem, Navigation } from '@/api/types'

export type CardState = 'ready' | 'notSetUp' | 'problem' | 'absent'

export interface HubCard {
  id: string
  icon: string
  /** The menu paths of the pages behind it. No path: a task without a page of its own (always there). */
  paths: string[]
}

export const CARDS: HubCard[] = [
  { id: 'recordings', icon: 'recordings', paths: ['/media', '/timers', '/guide'] },
  { id: 'tv', icon: 'stream', paths: ['/stream', '/control'] },
  { id: 'series', icon: 'series', paths: ['/library'] },
  { id: 'library', icon: 'library', paths: ['/library'] },
  { id: 'iptv', icon: 'list', paths: ['/iptv'] },
  { id: 'automation', icon: 'automation', paths: ['/automation'] },
  { id: 'ai', icon: 'recommendations', paths: ['/discovery'] },
  { id: 'apps', icon: 'extension', paths: ['/apps'] },
  { id: 'family', icon: 'user', paths: [] },
]

/**
 * A page that waits for a key or an address says so rather than looking broken.
 * A page that works and only misses an optional extra (Recordings without a
 * TMDB key) is ready: a fresh box must not open on "needs attention".
 */
export function itemState(item: NavItem): Exclude<CardState, 'absent'> {
  const problems = item.problems ?? []
  const notConfigured = problems.some((p) => p.code === 'connector.notConfigured')
  if (item.status === 'unavailable' && notConfigured) return 'notSetUp'
  if (item.status === 'degraded' && problems.length > 0 && problems.every((p) => p.code === 'connector.notConfigured')) return 'ready'
  if (item.status === 'unavailable' || item.status === 'degraded') return 'problem'
  return 'ready'
}

const RANK: Record<CardState, number> = { ready: 0, notSetUp: 1, problem: 2, absent: -1 }

/** The worst state among the pages of a card that this box has; 'absent' when it has none of them. */
export function cardState(card: HubCard, nav: Navigation | null): CardState | null {
  if (card.paths.length === 0) return null
  const items = (nav?.sections ?? []).flatMap((s) => s.items).filter((i) => card.paths.includes(i.path))
  if (items.length === 0) return 'absent'
  return items.map(itemState).reduce<CardState>((worst, s) => (RANK[s] > RANK[worst] ? s : worst), 'ready')
}
