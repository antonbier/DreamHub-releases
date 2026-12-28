import { reactive, readonly } from 'vue'

// The tour is open or it is not; there is nothing to remember between visits.
const state = reactive({ active: false })

export function useTour() {
  return {
    state: readonly(state),
    start() { state.active = true },
    end() { state.active = false },
  }
}

// "What's new" can be opened again from the profile menu; the dialog itself
// shows after an update (components/WhatsNewDialog.vue).
const news = reactive({ requested: 0 })

export function useWhatsNew() {
  return { state: readonly(news), open() { news.requested++ } }
}
