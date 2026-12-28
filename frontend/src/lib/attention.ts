// What counts as "needs attention". An integration that was never set up
// (TMDB, Plex, the AI key …) is an optional extra, not a fault: it does not
// count, and the pages do not repeat it. A page that cannot work without it
// still says so itself (HubStatusBanner), and the sidebar shows "Not set up
// yet". Only the real trouble counts: a box or service that does not answer,
// a login that fails, a missing dependency.
import type { Problem } from '@/api/types'

// A page that only a box with DreamHub has (box.notFull) is the same kind of
// thing on a Basic box: not a fault, the page says what it needs.
export const isNotSetUp = (p: Problem): boolean => p.code === 'connector.notConfigured' || p.code === 'box.notFull'

// The problems that are trouble: everything except an integration not set up.
export const realProblems = (problems: Problem[] | undefined): Problem[] => (problems ?? []).filter((p) => !isNotSetUp(p))

// Whether a hub or page in this state needs the household's attention.
export function needsAttention(status: string | undefined, problems: Problem[] | undefined): boolean {
  if (!status || status === 'available') return false
  // No reason given: something is wrong, say so. Only "not set up" reasons: not an alarm.
  return !problems?.length || realProblems(problems).length > 0
}

// A server that isn't always on — Plex or Jellyfin on a NAS that sleeps — being off is its
// normal state, not a fault (CLAUDE.md: such connectors degrade quietly). Its
// own page says so and the bell lists it without a warning; the status line,
// the sidebar's warning dot and the dashboard's "Needs attention" leave it out.
const NOT_ALWAYS_ON = ['Plex', 'Jellyfin / Emby']
export const isAsleep = (p: Problem): boolean => p.code === 'connector.unreachable' && NOT_ALWAYS_ON.includes(String(p.params?.connector ?? ''))

// needsAttention, less a sleeping server: whether to raise the alarm across the app.
export function raisesAlarm(status: string | undefined, problems: Problem[] | undefined): boolean {
  if (!needsAttention(status, problems)) return false
  const real = realProblems(problems)
  return real.length === 0 || !real.every(isAsleep)
}
