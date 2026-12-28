// Which part of the user guide belongs to which page, and what "Try it" offers
// for it. The ids are the guide's own anchors (`<!-- help: recordings -->`),
// the same in every language (backend/internal/help; a test there checks the
// guide still has each one).
import type { RouteLocationRaw } from 'vue-router'

const PREFIXES: [string, string][] = [
  ['/media', 'recordings'],
  ['/timers/series', 'series'],
  ['/library', 'library'],
  ['/guide', 'tv-guide'],
  ['/stream', 'live-tv'],
  ['/radio', 'radio'],
  ['/timers', 'timers'],
  ['/channels', 'channel-list'],
  ['/iptv', 'iptv'],
  ['/control', 'remote'],
  ['/device', 'box-admin'],
  ['/apps', 'apps'],
  ['/automation', 'automations'],
  ['/easy', 'simple-view'],
  ['/settings', 'setup-assistant'],
  ['/onboarding', 'setup-assistant'],
  ['/search', 'home'],
]

const AI_TABS: Record<string, string> = { assistant: 'ai-assistant', inbox: 'ai-inbox', connect: 'mcp' }
// Settings tabs that have a section of their own; the others open the setup
// assistant's section, which names every tab.
const SETTINGS_TOPICS: Record<string, string> = { profiles: 'profiles', boxes: 'boxes', access: 'tokens' }

/** The guide section for a page; AI Center follows its tab. */
export function topicFor(path: string, tab?: unknown): string {
  if (path === '/') return 'home'
  const settings = /^\/settings\/([^/]+)/.exec(path)
  if (settings && SETTINGS_TOPICS[settings[1]]) return SETTINGS_TOPICS[settings[1]]
  if (path === '/timers' && tab === 'series') return 'series'
  if (path.startsWith('/discovery')) return (typeof tab === 'string' && AI_TABS[tab]) || 'recommendations'
  return PREFIXES.find(([prefix]) => path === prefix || path.startsWith(prefix + '/'))?.[1] ?? 'home'
}

export interface HelpExample {
  id: string
  /** i18n key of the button's text. */
  label: string
  /** Where it goes; `text` is a localized sentence the page puts in its box. */
  to: (text: (key: string) => string) => RouteLocationRaw
}

const search: HelpExample = { id: 'search', label: 'help.examples.search', to: (text) => ({ path: '/search', query: { q: text('help.examples.searchText') } }) }

// Nothing here changes anything: each example opens an existing page with the
// start filled in (a rule's wizard, a question typed but not sent, a search).
export const EXAMPLES: Record<string, HelpExample[]> = {
  home: [search],
  recordings: [search],
  automations: [
    { id: 'recordingDone', label: 'help.examples.ruleRecordingDone', to: () => ({ path: '/automation', query: { template: 'recordingFinished' } }) },
    { id: 'diskFull', label: 'help.examples.ruleDiskFull', to: () => ({ path: '/automation', query: { template: 'diskLow' } }) },
  ],
  'ai-assistant': [
    { id: 'week', label: 'help.examples.askWeek', to: (text) => ({ path: '/discovery', query: { tab: 'assistant', q: text('help.examples.askWeekText') } }) },
    { id: 'space', label: 'help.examples.askSpace', to: (text) => ({ path: '/discovery', query: { tab: 'assistant', q: text('help.examples.askSpaceText') } }) },
  ],
  iptv: [{ id: 'search', label: 'help.examples.iptvSearch', to: () => ({ path: '/iptv', query: { q: 'ZDF' } }) }],
}
