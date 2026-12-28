// The profile's favourites (docs/SIMPLEVIEW_PLAN.md, E3): a star on a series
// of the recordings or on a Plex film or series. One list shared by the
// simple view's pages; the server keeps it per profile and box.
import { ref } from 'vue'
import { api } from '@/api/client'
import type { Favourite, FavouriteKind } from '@/api/types'

const list = ref<Favourite[]>([])
const loaded = ref(false)

// The series a recording belongs to, from its title:
//  - an episode file name ("FBI: Special Crime Unit - S01E08 - Der Schüler"):
//    everything before " - S01E08", so "FBI: Special Crime Unit" and
//    "FBI: Most Wanted" stay two series (checked on real titles);
//  - a short head before a colon ("Tatort: Borowski und das Haus am Meer"):
//    the head, "Tatort";
//  - anything else is its own series: the whole title.
export function seriesKey(title: string): string {
  const t = title.trim()
  const episode = /^(.+?)\s+-\s+S\d{1,2}E\d{1,4}\b/i.exec(t)
  if (episode) return episode[1].trim()
  const head = /^([^:]+?):\s+\S/.exec(t)?.[1]
  if (head && head.split(/\s+/).length <= 2) return head.trim()
  return t
}

export const foldTitle = (s: string) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase().trim()

export function useFavourites() {
  async function load(force = false) {
    if (loaded.value && !force) return
    try {
      list.value = (await api.favourites.list()).favourites
      loaded.value = true
    } catch {
      // A convenience: without the list nothing is starred, nothing breaks.
    }
  }
  const has = (kind: FavouriteKind, key: string) => list.value.some((f) => f.kind === kind && f.key === key)
  async function toggle(kind: FavouriteKind, key: string, title: string) {
    const on = !has(kind, key)
    // At once on screen, taken back if the server refuses.
    const before = list.value
    list.value = on ? [...before, { kind, key, title }] : before.filter((f) => !(f.kind === kind && f.key === key))
    try {
      await api.favourites.set(kind, key, title, on)
    } catch (err) {
      list.value = before
      throw err
    }
  }
  return { favourites: list, load, has, toggle }
}
