// The widget gallery (dashboard edit mode): which tab each built-in tile is
// shown under. The tiles themselves come from the backend's catalog; a type
// that is not listed here is shown under "More", so a tile added later is
// never lost. Texts: `dashboard.gallery.*` in the locale files.
export const GALLERY_TABS = ['watch', 'plan', 'system', 'smart', 'own'] as const
export type GalleryTab = (typeof GALLERY_TABS)[number]

export const TILE_TAB: Record<string, GalleryTab> = {
  'search.ask': 'watch',
  'control.nowPlaying': 'watch',
  'guide.favourites': 'watch',
  'library.continue': 'watch',
  'library.recent': 'watch',
  'guide.tonight': 'watch',
  'media.recent': 'watch',
  'stream.channels': 'watch',
  'remote.keys': 'watch',
  'timers.upcoming': 'plan',
  'timers.week': 'plan',
  'library.follows': 'plan',
  'library.requests': 'plan',
  'hubs.status': 'system',
  'help.firstSteps': 'system',
  'inbox.proposals': 'smart',
  'extensions.tiles': 'own',
}

export const tabOf = (type: string): GalleryTab => TILE_TAB[type] ?? 'own'

// The little picture each gallery card shows: a drawn outline of the widget
// (no real data, no request), one of a few shapes. A type that is not listed
// gets the plain list, so a tile added later still has a picture.
export type PreviewKind = 'player' | 'list' | 'posters' | 'keys' | 'meter' | 'status' | 'steps' | 'chips'

export const TILE_PREVIEW: Record<string, PreviewKind> = {
  'search.ask': 'chips',
  'control.nowPlaying': 'player',
  'guide.favourites': 'list',
  'library.continue': 'posters',
  'library.recent': 'posters',
  'guide.tonight': 'list',
  'media.recent': 'list',
  'stream.channels': 'list',
  'remote.keys': 'keys',
  'timers.upcoming': 'list',
  'timers.week': 'chips',
  'library.follows': 'list',
  'library.requests': 'list',
  'hubs.status': 'status',
  'help.firstSteps': 'steps',
  'inbox.proposals': 'steps',
  'extensions.tiles': 'chips',
}

export const previewOf = (type: string): PreviewKind => TILE_PREVIEW[type] ?? 'list'
