import type { EpRow } from '@/components/library/LibraryEpisodes.vue'

// The questions the episode list answers (docs/archive/PLAN_LIBRARY_UX2.md): what is
// still to watch, what lies on the server and on the box, what only on one of
// them, and what is on neither. One definition for the filter bar, the season
// tiles and the list, so their numbers cannot disagree.
export const EP_FILTERS = ['all', 'unseen', 'both', 'serverOnly', 'boxOnly', 'missing'] as const
export type EpFilter = (typeof EP_FILTERS)[number]

const seen = (r: EpRow) => r.copies.some((c) => c.watched)
const hasServer = (r: EpRow) => r.copies.some((c) => c.kind === 'server')
const hasBox = (r: EpRow) => r.copies.some((c) => c.kind === 'box')

export const epMatches: Record<EpFilter, (r: EpRow) => boolean> = {
  all: () => true,
  unseen: (r) => r.copies.length > 0 && !seen(r),
  both: (r) => hasServer(r) && hasBox(r),
  serverOnly: (r) => hasServer(r) && !hasBox(r),
  boxOnly: (r) => hasBox(r) && !hasServer(r),
  missing: (r) => r.copies.length === 0 && !!r.missing,
}
