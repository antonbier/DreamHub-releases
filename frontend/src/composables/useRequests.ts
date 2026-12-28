// What the request manager (Jellyseerr) says about the titles on the watchlist:
// read when the list is shown, never stored. "configured" is false when no
// manager is set up, and then nothing about requests is shown.
import { ref } from 'vue'
import { api } from '@/api/client'
import type { LibraryRequestState, LibraryWatchEntry } from '@/api/types'

/** The key the request manager is asked by: kind and TMDB number, or '' when there is none. */
export function requestKey(e: Pick<LibraryWatchEntry, 'kind' | 'ids'>): string {
  const id = (e.ids ?? []).find((x) => /^tmdb:\d+$/.test(x))
  return id ? `${e.kind}:${id.slice(5)}` : ''
}

export function useRequests() {
  const configured = ref(false)
  const available = ref(true)
  const states = ref<Record<string, LibraryRequestState>>({})

  async function load(entries: LibraryWatchEntry[]): Promise<void> {
    const keys = [...new Set(entries.map(requestKey).filter(Boolean))].slice(0, 40)
    if (keys.length === 0) return
    try {
      const r = await api.library.requests(keys)
      configured.value = r.configured
      available.value = r.available
      states.value = r.states
    } catch {
      available.value = false
    }
  }
  return { configured, available, states, load }
}
