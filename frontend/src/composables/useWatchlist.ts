// The watchlist the whole household shares (GET /api/v1/library/watchlist):
// one list for every heart on the screen, loaded once. Remembering and
// forgetting change nothing on a server or the box, so they are written
// directly. A heart that cannot be saved says so and stays as it was.
import { computed, ref } from 'vue'
import { api } from '@/api/client'
import type { LibraryWatchBody, LibraryWatchEntry } from '@/api/types'

const entries = ref<LibraryWatchEntry[]>([])
const loaded = ref(false)
const failed = ref(false)
let inflight: Promise<void> | null = null

async function load(force = false): Promise<void> {
  if (loaded.value && !force) return
  inflight ??= Promise.resolve()
    .then(() => api.library.watchlist())
    .then((r) => {
      entries.value = r.watchlist
      loaded.value = true
      failed.value = false
    })
    .catch(() => {
      failed.value = true
    })
    .finally(() => {
      inflight = null
    })
  return inflight
}

/** A title is on the list by its key or by any server entry it is shown on. */
function isRemembered(key: string | undefined, places: { instance: string; ref: string }[] = []): LibraryWatchEntry | undefined {
  return entries.value.find(
    (e) => (key && e.titleKey === key) || places.some((p) => e.sources.some((s) => s.instance === p.instance && s.ref === p.ref)),
  )
}

const norm = (s: string) =>
  s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().replace(/[^\p{L}\p{N}]+/gu, ' ').trim()

/**
 * A title seen somewhere that knows no library key (the guide, a recommendation)
 * is on the list when an id agrees, or when kind and normalised title agree and
 * the years do not contradict (the way a film is recognised elsewhere).
 */
function isRememberedTitle(t: { kind: 'film' | 'series'; title: string; year?: number; ids?: string[] }): LibraryWatchEntry | undefined {
  const ids = t.ids ?? []
  const name = norm(t.title)
  return entries.value.find(
    (e) =>
      (e.ids ?? []).some((i) => ids.includes(i)) ||
      (e.kind === t.kind && norm(e.title) === name && (!e.year || !t.year || e.year === t.year)),
  )
}

async function add(body: LibraryWatchBody): Promise<LibraryWatchEntry> {
  const { entry } = await api.library.watchAdd(body)
  entries.value = [entry, ...entries.value.filter((e) => e.titleKey !== entry.titleKey)]
  return entry
}

async function remove(key: string): Promise<void> {
  await api.library.watchRemove(key)
  entries.value = entries.value.filter((e) => e.titleKey !== key)
}

export function useWatchlist() {
  return { entries, loaded, failed, count: computed(() => entries.value.length), load, isRemembered, isRememberedTitle, add, remove }
}

/** For tests: forget what was loaded. */
export function resetWatchlist() {
  entries.value = []
  loaded.value = false
  failed.value = false
  inflight = null
}
