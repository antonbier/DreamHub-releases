// The order of the recordings in a folder of the Recordings page. The backend
// already lists a folder newest first (GET /media/movies), so that is the
// default; the others sort here. Kept per
// browser; a storage that throws (private window, blocked site data) just
// leaves the default.
import type { Movie } from '@/api/types'
import { titleFromFileName } from '@/lib/titles'

export type RecordingSort = 'newest' | 'oldest' | 'title' | 'titleDesc'

const KEY = 'dreamhub.media.sort'
const ALL: readonly RecordingSort[] = ['newest', 'oldest', 'title', 'titleDesc']

export function loadRecordingSort(): RecordingSort {
  try {
    const v = localStorage.getItem(KEY)
    // 'box' and 'date' were the first build's names for what is now 'newest'
    return (ALL as readonly string[]).includes(v ?? '') ? (v as RecordingSort) : 'newest'
  } catch {
    return 'newest'
  }
}

export function saveRecordingSort(by: RecordingSort): void {
  try {
    localStorage.setItem(KEY, by)
  } catch {
    // not kept; the page still sorts
  }
}

// sortRecordings returns a new array. Titles sort as the language does ("Folge 2"
// before "Folge 10", case and accents ignored; no title → the file name), equal
// titles newest first; equal times keep the order they came in.
export function sortRecordings(movies: readonly Movie[], by: RecordingSort, locale: string): Movie[] {
  const out = movies.slice()
  if (by === 'title' || by === 'titleDesc') {
    const coll = new Intl.Collator(locale, { numeric: true, sensitivity: 'base' })
    const dir = by === 'title' ? 1 : -1
    // the title the row shows (RecordingRow): a title that is a file name is cut to its title part
    const name = (x: Movie) => (x.isRecording ? titleFromFileName(x.title) : x.title) || x.filename.slice(x.filename.lastIndexOf('/') + 1).replace(/\.[^.]*$/, '')
    out.sort((a, b) => dir * coll.compare(name(a), name(b)) || b.time - a.time)
  } else {
    const dir = by === 'newest' ? 1 : -1
    out.sort((a, b) => dir * (b.time - a.time))
  }
  return out
}
