// The AI Center's tabs and the names older links used for them
// (docs/archive/assistant/UX_PLAN.md, U2). The hub id and the route stay
// "discovery"; only the tab names changed, so ?tab=proposals (the
// proposal.new notification, bookmarks) and ?tab=ask keep landing on the
// right tab.
export type DiscoveryTab = 'assistant' | 'inbox' | 'recommendations' | 'connect'

const names = new Map<string, DiscoveryTab>([
  ['assistant', 'assistant'],
  ['ask', 'assistant'],
  ['inbox', 'inbox'],
  ['proposals', 'inbox'],
  ['recommendations', 'recommendations'],
  ['connect', 'connect'],
  ['connections', 'connect'],
])

// The tab a ?tab= value names, when the profile may see it; else the
// fallback.
export function resolveDiscoveryTab(query: unknown, visible: DiscoveryTab[], fallback: DiscoveryTab): DiscoveryTab {
  const raw = Array.isArray(query) ? query[0] : query
  const tab = typeof raw === 'string' ? names.get(raw) : undefined
  return tab && visible.includes(tab) ? tab : fallback
}
