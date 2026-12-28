// The boxes as sources of the library (`GET /api/v1/library/boxes`): shared by
// the library page, the source list of a title and the Boxes settings. A box
// that is not the selected one is reached with `?box=<id>` (the box page).
import { computed, ref } from 'vue'
import { api } from '@/api/client'
import type { LibraryBoxSource } from '@/api/types'

const boxes = ref<LibraryBoxSource[]>([])
const loaded = ref(false)
const failed = ref(false)

export function resetLibraryBoxes() {
  boxes.value = []
  loaded.value = false
  failed.value = false
}

export function useLibraryBoxes() {
  async function load(): Promise<void> {
    try {
      boxes.value = (await api.library.boxes()).boxes
      failed.value = false
    } catch {
      // No answer (a profile that may not look, an older box): the library is the selected box's alone.
      boxes.value = []
      failed.value = true
    } finally {
      loaded.value = true
    }
  }
  const shown = computed(() => boxes.value.filter((b) => b.shown && !b.capped))
  const selected = computed(() => boxes.value.find((b) => b.selected))
  /** The box id to put in an address for a recording of this instance; none for the selected box. */
  const boxIdOf = (instance: string) => {
    const b = boxes.value.find((x) => x.instance === instance)
    return b && !b.selected ? b.id : undefined
  }
  const nameOf = (instance: string) => boxes.value.find((x) => x.instance === instance)?.name ?? ''
  return { boxes, loaded, failed, shown, selected, boxIdOf, nameOf, load }
}
