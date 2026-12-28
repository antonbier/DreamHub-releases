// A section the person can fold: open or closed, remembered per browser
// (localStorage, never sent anywhere).
import { ref, watch } from 'vue'

const PREFIX = 'dreamhub.fold.'

export function useFold(name: string, openByDefault: boolean) {
  const key = PREFIX + name
  let initial = openByDefault
  try {
    const v = localStorage.getItem(key)
    if (v === '0') initial = false
    else if (v === '1') initial = true
  } catch {
    /* storage may be off: the default stands */
  }
  const open = ref(initial)
  watch(open, (v) => {
    try {
      localStorage.setItem(key, v ? '1' : '0')
    } catch {
      /* not remembered */
    }
  })
  /** For a `<details @toggle>`: follow what the browser did. */
  function onToggle(ev: Event) {
    open.value = (ev.target as HTMLDetailsElement).open
  }
  return { open, onToggle }
}
