// Old IPTV addresses (docs/IPTV_REWORK.md §6, "Old links keep working"). IPTV
// used to be five tabs, each its own address (?tab=); it is one page now. A
// link or bookmark with a tab lands on the page, and where the tab was a
// place of its own the sheet or dialog that took its place opens over it
// (`open`, read by IptvChannels). `q`, `source`, `scope`, `group` and `folder`
// keep their meaning; anything else is dropped.
import type { LocationQuery, LocationQueryRaw } from 'vue-router'

const KEEP = ['q', 'source', 'scope', 'group', 'folder']

// What a tab became: guide files are in the Sources & programme sheet, the
// providers and Netcast's sources in Manage sources; Channels and Bouquets
// (and the old ?tab=iptv) are the page itself.
const OPENS: Record<string, string> = { guide: 'sources', providers: 'manage', netcast: 'manage' }

/** The query the IPTV page is opened with for an old address's query. */
export function iptvQuery(query: LocationQuery): LocationQueryRaw {
  const out: LocationQueryRaw = {}
  for (const k of KEEP) {
    const v = query[k]
    if (typeof v === 'string' && v !== '') out[k] = v
  }
  const tab = typeof query.tab === 'string' ? query.tab : ''
  const open = OPENS[tab] ?? (typeof query.open === 'string' ? query.open : '')
  if (['sources', 'manage', 'add'].includes(open)) out.open = open
  return out
}

/** True when the address carries something only an old link has. */
export function isOldIptvLink(query: LocationQuery): boolean {
  return 'tab' in query
}
