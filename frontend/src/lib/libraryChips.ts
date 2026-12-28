// The source chip of the library, remembered per profile (X-D2), like the
// search filters (searchFilters.ts): the choice is a convenience kept on this
// device, never a setting of the household.
const key = (user: string | null) => `dreamhub.libraryChips.${user ?? ''}`

/** The remembered chip: '' is *All sources*, null is nothing remembered. */
export function loadChip(user: string | null): string | null {
  try {
    const raw = JSON.parse(localStorage.getItem(key(user)) ?? 'null')
    return raw && typeof raw.source === 'string' ? raw.source.slice(0, 120) : null
  } catch {
    return null
  }
}

export function saveChip(user: string | null, source: string) {
  try {
    localStorage.setItem(key(user), JSON.stringify({ source }))
  } catch {
    /* private mode: only a convenience */
  }
}
