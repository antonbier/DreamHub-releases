// Something on the simple view changed what the TV shows (a channel switch, a
// recording or film started, a remote key). The line at the top
// (components/easy/NowPlayingLine.vue) asks the box again right away instead
// of waiting for its ten-second round, so it never names the old programme
// after the person has just switched.
const EVENT = 'dreamhub:tv-change'

export function announceTvChange() {
  window.dispatchEvent(new Event(EVENT))
}

/** Calls cb on every change; returns the function that stops listening. */
export function onTvChange(cb: () => void): () => void {
  window.addEventListener(EVENT, cb)
  return () => window.removeEventListener(EVENT, cb)
}
