// The library hub's servers (`GET /api/v1/library/instances`), shared by
// everything that asks "is a media server connected?": the library page, the
// first steps, the tour. One request per load; nothing is stored here.
import { computed, ref } from 'vue'
import { api } from '@/api/client'
import type { LibraryInstance } from '@/api/types'

const instances = ref<LibraryInstance[]>([])
const loaded = ref(false)
const failed = ref(false)
let inflight: Promise<void> | null = null

const KIND_NAMES: Record<string, string> = { plex: 'Plex', jellyfin: 'Jellyfin', emby: 'Emby' }

export function useLibrary() {
  async function load(): Promise<void> {
    inflight ??= (async () => {
      try {
        instances.value = (await api.library.instances()).instances
        failed.value = false
      } catch {
        // A profile that may not look, or a box that does not answer: the
        // page says nothing is known rather than that nothing is connected.
        failed.value = true
      } finally {
        loaded.value = true
        inflight = null
      }
    })()
    return inflight
  }

  /** Servers that have answered once (a pending one has no id of its own yet). */
  const servers = computed(() => instances.value.filter((i) => !i.pending))
  const hasServers = computed(() => instances.value.length > 0)
  const anyOnline = computed(() => instances.value.some((i) => i.online))

  /** Asks again (after a server was added, changed or removed). */
  async function refresh(): Promise<void> {
    await inflight
    inflight = null
    return load()
  }

  /**
   * A server's name for the screens. Two servers with the same name (a Plex
   * and a Jellyfin on one machine, or two *Unraid*) are told apart by their
   * kind, and by a number when the kind is the same too.
   */
  function instanceLabel(id: string): string {
    const all = instances.value
    const me = all.find((i) => i.id === id)
    if (!me) return id
    const same = all.filter((i) => i.name.trim().toLowerCase() === me.name.trim().toLowerCase())
    if (same.length < 2) return me.name
    const brand = KIND_NAMES[me.kind] ?? me.kind
    const sameKind = same.filter((i) => i.kind === me.kind)
    return sameKind.length < 2 ? `${me.name} (${brand})` : `${me.name} (${brand} ${sameKind.indexOf(me) + 1})`
  }

  return { instances, servers, instanceLabel, loaded, failed, hasServers, anyOnline, load, refresh }
}

/** For tests: back to a library that has not been asked yet. */
export function resetLibrary() {
  instances.value = []
  loaded.value = false
  failed.value = false
  inflight = null
}
