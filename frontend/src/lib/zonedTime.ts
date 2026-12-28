// Wall-clock times in the display time zone (useDisplayTimeZone), for
// views that ask for "today at 20:00" or "tomorrow's TV day" — the
// browser's own zone may differ from the one the user reads times in.

// The zone's offset from UTC at a moment, in milliseconds.
function offsetAt(ms: number, timeZone: string | undefined): number {
  const parts = new Intl.DateTimeFormat('en-US', {
    timeZone,
    hourCycle: 'h23',
    year: 'numeric',
    month: '2-digit',
    day: '2-digit',
    hour: '2-digit',
    minute: '2-digit',
    second: '2-digit',
  }).formatToParts(ms)
  const get = (type: string) => Number(parts.find((p) => p.type === type)?.value)
  const asUTC = Date.UTC(get('year'), get('month') - 1, get('day'), get('hour'), get('minute'), get('second'))
  return asUTC - Math.floor(ms / 1000) * 1000
}

// dayKey is a moment's date in the zone, as YYYY-MM-DD.
export function dayKey(unixSeconds: number, timeZone: string | undefined): string {
  return new Intl.DateTimeFormat('en-CA', { year: 'numeric', month: '2-digit', day: '2-digit', timeZone }).format(unixSeconds * 1000)
}

// zonedUnix is the Unix time of hh:mm in the zone, dayOffset days after
// the zone's today (DST-safe: the offset is taken at the target time).
export function zonedUnix(timeZone: string | undefined, dayOffset: number, hh: number, mm: number, nowMs = Date.now()): number {
  const [y, m, d] = dayKey(nowMs / 1000, timeZone).split('-').map(Number)
  const guess = Date.UTC(y, m - 1, d + dayOffset, hh, mm)
  let t = guess - offsetAt(guess, timeZone)
  t = guess - offsetAt(t, timeZone)
  return Math.floor(t / 1000)
}

// unixToLocalInput is a moment as the value of a datetime-local input
// ("2026-11-26T20:15") in the zone.
export function unixToLocalInput(unixSeconds: number, timeZone: string | undefined): string {
  const parts = new Intl.DateTimeFormat('en-CA', { timeZone, hourCycle: 'h23', year: 'numeric', month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit' }).formatToParts(unixSeconds * 1000)
  const get = (type: string) => parts.find((p) => p.type === type)?.value ?? '00'
  return `${get('year')}-${get('month')}-${get('day')}T${get('hour')}:${get('minute')}`
}

// localInputToUnix is the reverse: wall-clock time in the zone to Unix
// seconds (DST-safe like zonedUnix); NaN for a value that is not a date.
export function localInputToUnix(value: string, timeZone: string | undefined): number {
  const m = /^(\d{4})-(\d{2})-(\d{2})T(\d{2}):(\d{2})/.exec(value)
  if (!m) return NaN
  const guess = Date.UTC(Number(m[1]), Number(m[2]) - 1, Number(m[3]), Number(m[4]), Number(m[5]))
  let t = guess - offsetAt(guess, timeZone)
  t = guess - offsetAt(t, timeZone)
  return Math.floor(t / 1000)
}
