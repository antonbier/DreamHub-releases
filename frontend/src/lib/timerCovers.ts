import type { Timer } from '@/api/types'

// A timer's window includes its margins, so it starts a little before the
// programme and ends a little after it. A hand-made timer may start or end a
// few minutes inside it; this much slack still counts as "this programme".
const SLACK_SECONDS = 5 * 60

// The enabled timer that records this programme, if there is one: same
// channel, and its window covers the programme (within the slack).
export function timerCovers(timers: Timer[], p: { serviceReference: string; start: number; duration: number }): Timer | undefined {
  return timers.find(
    (t) => !t.disabled && !t.justPlay && t.serviceReference === p.serviceReference && t.begin <= p.start + SLACK_SECONDS && t.end >= p.start + p.duration - SLACK_SECONDS,
  )
}
