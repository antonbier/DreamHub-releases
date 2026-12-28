// The Mediathek's filters (docs/design/library-filters-mock.html): a plain
// object in the address (`?genres=Drama,Krimi&ages=0,6&rating=7 …`), so a
// reload or Back keeps them, and the chips that show what is on.

export interface LibraryExtraFilters {
  genres: string[]
  places: string[]
  ages: string[]
  runtimes: string[]
  /** Lowest rating 0-10; 0 = off. */
  ratingMin: number
  added: '' | '7d' | '30d' | 'year'
  /** Year range; 0 = open. */
  yearFrom: number
  yearTo: number
}

export const AGES = ['0', '6', '12', '16', '18', 'unknown'] as const
export const RUNTIMES = ['0-30', '30-60', '60-90', '90-120', '120-'] as const
export const ADDED = ['7d', '30d', 'year'] as const
export const RATINGS = [6, 7, 8] as const

export function emptyExtra(): LibraryExtraFilters {
  return { genres: [], places: [], ages: [], runtimes: [], ratingMin: 0, added: '', yearFrom: 0, yearTo: 0 }
}

const list = (v: unknown): string[] => (typeof v === 'string' ? v.split(',').map((x) => x.trim()).filter(Boolean).slice(0, 40) : [])
const int = (v: unknown): number => {
  const n = typeof v === 'string' ? Number.parseInt(v, 10) : 0
  return Number.isFinite(n) && n > 0 && n < 3000 ? n : 0
}

/** The filters in an address query (unknown or malformed values are dropped). */
export function extraFromQuery(q: Record<string, unknown>): LibraryExtraFilters {
  const rating = int(q.rating)
  const added = typeof q.added === 'string' && (ADDED as readonly string[]).includes(q.added) ? (q.added as LibraryExtraFilters['added']) : ''
  return {
    genres: list(q.genres),
    places: list(q.places),
    ages: list(q.ages).filter((a) => (AGES as readonly string[]).includes(a)),
    runtimes: list(q.runtimes).filter((r) => (RUNTIMES as readonly string[]).includes(r)),
    ratingMin: rating >= 1 && rating <= 10 ? rating : 0,
    added,
    yearFrom: int(q.yearFrom),
    yearTo: int(q.yearTo),
  }
}

/** The address query for the filters; what is off is left out (undefined removes the key). */
export function extraToQuery(f: LibraryExtraFilters): Record<string, string | undefined> {
  const join = (a: string[]) => (a.length ? a.join(',') : undefined)
  return {
    genres: join(f.genres),
    places: join(f.places),
    ages: join(f.ages),
    runtimes: join(f.runtimes),
    rating: f.ratingMin ? String(f.ratingMin) : undefined,
    added: f.added || undefined,
    yearFrom: f.yearFrom ? String(f.yearFrom) : undefined,
    yearTo: f.yearTo ? String(f.yearTo) : undefined,
  }
}

export function activeCount(f: LibraryExtraFilters): number {
  return f.genres.length + f.places.length + f.ages.length + f.runtimes.length + (f.ratingMin ? 1 : 0) + (f.added ? 1 : 0) + (f.yearFrom || f.yearTo ? 1 : 0)
}

export function sameExtra(a: LibraryExtraFilters, b: LibraryExtraFilters): boolean {
  return JSON.stringify(extraToQuery(a)) === JSON.stringify(extraToQuery(b))
}

/** The list a runtime bucket is in words: "0-30" -> "–30", "120-" -> "120+". */
export function runtimeLabel(r: string): string {
  const [a, b] = r.split('-')
  return b ? `${a}–${b}` : `${a}+`
}
