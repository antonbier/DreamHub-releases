// The Help panel's open/closed state, shared by the top bar's button, the
// setup wizard and the "First steps" card, so any of them can open it at a
// section. Session-only, like the remote panel's.
import { ref } from 'vue'

const OPENED_KEY = 'dreamhub.helpOpened'
function readOpened(): boolean {
  try {
    return localStorage.getItem(OPENED_KEY) === '1'
  } catch {
    return false
  }
}
const isOpen = ref(false)
/** The guide has been opened at least once on this device ("First steps" ticks "read the guide"). */
const everOpened = ref(readOpened())
function remember() {
  everOpened.value = true
  try {
    localStorage.setItem(OPENED_KEY, '1')
  } catch {
    // Not remembered; the tick holds for this visit.
  }
}
/** The section to show when the panel opens; null = the page's own. */
const request = ref<string | null>(null)

export function useHelp() {
  return {
    isOpen,
    everOpened,
    request,
    open(section?: string) {
      request.value = section ?? null
      isOpen.value = true
      remember()
    },
    close() {
      isOpen.value = false
    },
    toggle() {
      request.value = null
      isOpen.value = !isOpen.value
      if (isOpen.value) remember()
    },
  }
}
