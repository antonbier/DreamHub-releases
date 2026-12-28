import { onBeforeUnmount, onMounted, ref } from 'vue'

/**
 * The current time as a ref (epoch milliseconds) that keeps moving while a
 * view stays open: a programme that starts or ends, a timer that expires, a
 * day that turns over (review W02, W03, W09, W11). It ticks on an interval and
 * again when the tab comes back to the front, because timers of a hidden tab
 * are throttled. `tick()` refreshes it on demand, e.g. before a reload.
 */
export function useNow(intervalMs = 20_000) {
  const now = ref(Date.now())
  const tick = () => {
    now.value = Date.now()
  }
  const onVisible = () => {
    if (document.visibilityState === 'visible') tick()
  }
  let id: ReturnType<typeof setInterval> | undefined
  onMounted(() => {
    tick()
    id = setInterval(tick, intervalMs)
    document.addEventListener('visibilitychange', onVisible)
    window.addEventListener('focus', tick)
  })
  onBeforeUnmount(() => {
    clearInterval(id)
    document.removeEventListener('visibilitychange', onVisible)
    window.removeEventListener('focus', tick)
  })
  return { now, tick }
}
