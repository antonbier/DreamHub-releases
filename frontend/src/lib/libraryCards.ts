// The four cards of the library's empty state, and of the tour stop that
// explains the same page (docs/PLAN_LIBRARY.md, "Screens" 2): one list, so the
// two never say different things. Texts: `library.cards.<id>.title|text|action`.
import type { RouteLocationRaw } from 'vue-router'

export interface LibraryCard {
  id: 'connect' | 'remember' | 'follow' | 'box'
  icon: string
  to: RouteLocationRaw
}

export const LIBRARY_CARDS: LibraryCard[] = [
  // Settings → Mediathek takes over in L2b.
  { id: 'connect', icon: 'library', to: '/settings/library' },
  // The watchlist arrives in stage 6; until then the search finds a title.
  { id: 'remember', icon: 'search', to: '/search' },
  { id: 'follow', icon: 'series', to: '/library?tab=series' },
  { id: 'box', icon: 'recordings', to: '/media' },
]
