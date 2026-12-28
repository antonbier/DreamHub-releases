// Byte sizes for the UI. Decimal units (1 GB = 1000³ bytes), matching how
// Enigma2 itself reports sizes (CONCEPT.md, "Units"), formatted per locale
// through Intl — never hand-built strings (PRINCIPLES.md).
const UNITS = ['byte', 'kilobyte', 'megabyte', 'gigabyte', 'terabyte'] as const

export function formatBytes(bytes: number, locale: string): string {
  let value = bytes
  let unit = 0
  while (value >= 1000 && unit < UNITS.length - 1) {
    value /= 1000
    unit++
  }
  return new Intl.NumberFormat(locale, {
    style: 'unit',
    unit: UNITS[unit],
    unitDisplay: 'short',
    // 1.5 MB, 830 MB, 1.2 GB: a decimal only where the number is small or big units.
    maximumFractionDigits: unit >= 3 || (unit >= 1 && value < 10) ? 1 : 0,
  }).format(value)
}

// A size as the box writes it in /web/deviceinfo ("263.947 GB", "2 TB"), in
// the box's own unit and number but formatted per locale: German reads the
// raw "263.947 GB" as 263 thousand. Anything else is shown as it came.
export function formatBoxSize(text: string, locale: string): string {
  const m = /^\s*([\d.]+)\s*([KMGT]?B)\s*$/i.exec(text)
  const value = m ? Number(m[1]) : NaN
  if (!m || !Number.isFinite(value)) return text
  const unit = UNITS[['B', 'KB', 'MB', 'GB', 'TB'].indexOf(m[2].toUpperCase())]
  return new Intl.NumberFormat(locale, { style: 'unit', unit, unitDisplay: 'short', maximumFractionDigits: value < 10 ? 2 : 1 }).format(value)
}

// A start time for a short list that may span several days: just the time
// when it's today, the weekday too within the coming week, else the date —
// so "08:52" never silently means "the day after tomorrow". Days are
// compared in the display time zone, not the browser's.
export function formatWhen(unixSeconds: number, locale: string, timeZone: string | undefined, now = Date.now()): string {
  const day = new Intl.DateTimeFormat('en-CA', { year: 'numeric', month: '2-digit', day: '2-digit', timeZone })
  const at = unixSeconds * 1000
  const time: Intl.DateTimeFormatOptions = { hour: '2-digit', minute: '2-digit', timeZone }
  if (day.format(at) === day.format(now)) return new Intl.DateTimeFormat(locale, time).format(at)
  if (at > now && at - now < 6 * 86400_000) return new Intl.DateTimeFormat(locale, { ...time, weekday: 'short' }).format(at)
  return new Intl.DateTimeFormat(locale, { ...time, day: 'numeric', month: 'short' }).format(at)
}

// Whole minutes ("14 min", "14 Min."), rounded, per locale.
export function formatMinutes(seconds: number, locale: string): string {
  return new Intl.NumberFormat(locale, { style: 'unit', unit: 'minute', unitDisplay: 'short', maximumFractionDigits: 0 }).format(
    Math.round(seconds / 60),
  )
}

// A position inside a recording, h:mm:ss or m:ss — a clock reading, the
// same in every language.
export function formatPosition(seconds: number): string {
  const s = Math.max(0, Math.floor(seconds))
  const h = Math.floor(s / 3600)
  const m = Math.floor((s % 3600) / 60)
  const ss = String(s % 60).padStart(2, '0')
  return h > 0 ? `${h}:${String(m).padStart(2, '0')}:${ss}` : `${m}:${ss}`
}

// Every date and time on screen goes through here, so one screen never mixes
// "20:15" with "8:15 PM": the hour cycle is the language's own, never forced.
// `at` is a moment (milliseconds, or a Date); the zone is the display zone
// (useDisplayTimeZone), undefined for the browser's.
export type MomentKind =
  | 'time' // 20:15 / 8:15 PM
  | 'date' // Oct 25, 2026
  | 'dateShort' // 10/25/26
  | 'dateTime' // Oct 25, 2026, 8:15 PM
  | 'dateTimeShort' // 10/25/26, 8:15 PM
  | 'dateTimeSeconds' // 10/25/26, 8:15:09 PM
  | 'weekdayTime' // Sun 20:15
  | 'dayChip' // Sun 25/10
  | 'dayLong' // Sunday, October 25
  | 'dayTime' // Sun, Oct 25, 20:15

const MOMENTS: Record<MomentKind, Intl.DateTimeFormatOptions> = {
  time: { timeStyle: 'short' },
  date: { dateStyle: 'medium' },
  dateShort: { dateStyle: 'short' },
  dateTime: { dateStyle: 'medium', timeStyle: 'short' },
  dateTimeShort: { dateStyle: 'short', timeStyle: 'short' },
  dateTimeSeconds: { dateStyle: 'short', timeStyle: 'medium' },
  weekdayTime: { weekday: 'short', hour: 'numeric', minute: '2-digit' },
  dayChip: { weekday: 'short', day: 'numeric', month: 'numeric' },
  dayLong: { weekday: 'long', day: 'numeric', month: 'long' },
  dayTime: { weekday: 'short', day: 'numeric', month: 'short', hour: 'numeric', minute: '2-digit' },
}

const formatters = new Map<string, Intl.DateTimeFormat>()

export function formatMoment(at: number | Date, kind: MomentKind, locale: string, timeZone?: string): string {
  const key = `${locale}|${timeZone ?? ''}|${kind}`
  let f = formatters.get(key)
  if (!f) {
    f = new Intl.DateTimeFormat(locale, { ...MOMENTS[kind], timeZone })
    formatters.set(key, f)
  }
  return f.format(at)
}

// "5 minutes ago" / "vor 3 Stunden": how long since `at`, in the largest whole
// unit up to days, through Intl so the words follow the interface language.
export function formatAgo(at: string | Date, locale: string, now: Date = new Date()): string {
  const seconds = Math.max(0, Math.round((now.getTime() - new Date(at).getTime()) / 1000))
  const rtf = new Intl.RelativeTimeFormat(locale, { numeric: 'auto' })
  if (seconds < 3600) return rtf.format(-Math.floor(seconds / 60), 'minute')
  if (seconds < 86400) return rtf.format(-Math.floor(seconds / 3600), 'hour')
  return rtf.format(-Math.floor(seconds / 86400), 'day')
}
