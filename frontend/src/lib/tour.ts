// The optional guided tour: each step goes to a page and says in a sentence or
// two what it is for. A step whose page the profile cannot reach (no link in the
// menu) is left out when the tour starts. Texts: `tour.<id>.title|text`.
export interface TourStep {
  id: string
  /** The page; the matching menu link is highlighted while the step shows. */
  route: string
}

// The order of the menu (Media, Program, Box, DreamHub), so the tour walks down the sidebar; the titles are
// the menu labels.
export const TOUR_STEPS: TourStep[] = [
  { id: 'dashboard', route: '/' },
  { id: 'media', route: '/media' },
  { id: 'library', route: '/library' },
  { id: 'iptv', route: '/iptv' },
  { id: 'guide', route: '/guide' },
  { id: 'stream', route: '/stream' },
  { id: 'radio', route: '/radio' },
  { id: 'timers', route: '/timers' },
  { id: 'channels', route: '/channels' },
  { id: 'device', route: '/device' },
  { id: 'discovery', route: '/discovery' },
  { id: 'apps', route: '/apps' },
  { id: 'settings', route: '/settings' },
]
