// The detail panel of an internet channel shows its programme one day at a
// time, with a strip of days. A day is a calendar day in the display time zone
// (UTC inside, local on screen), so the days are keyed "2026-10-27" and
// counted by calendar arithmetic, not by adding 24 hours (a clock change makes
// a day 23 or 25 hours long).

export interface GuideItem {
  title: string
  start: number
  end: number
}

export function dayKey(sec: number, timeZone?: string): string {
  return new Intl.DateTimeFormat('en-CA', { year: 'numeric', month: '2-digit', day: '2-digit', timeZone }).format(sec * 1000)
}

// The key n calendar days after another.
export function addDays(key: string, n: number): string {
  const [y, m, d] = key.split('-').map(Number)
  return new Date(Date.UTC(y, m - 1, d + n)).toISOString().slice(0, 10)
}

// Today and the days after it.
export function dayStrip(nowSec: number, days: number, timeZone?: string): string[] {
  const today = dayKey(nowSec, timeZone)
  return Array.from({ length: days }, (_, i) => addDays(today, i))
}

// A day's programmes: those that start on it, in time order. One that began
// the evening before and runs into the day is listed on the day it began.
export function programmesOn(list: GuideItem[], key: string, timeZone?: string): GuideItem[] {
  return list.filter((p) => dayKey(p.start, timeZone) === key).sort((a, b) => a.start - b.start)
}

// The days (keys) that have anything, so the strip can mark an empty one.
export function daysWithProgrammes(list: GuideItem[], timeZone?: string): Set<string> {
  return new Set(list.map((p) => dayKey(p.start, timeZone)))
}

// A day's label for the strip: the weekday and the date, in the display zone.
export function dayLabel(key: string, locale: string): { weekday: string; date: string } {
  const [y, m, d] = key.split('-').map(Number)
  const at = Date.UTC(y, m - 1, d, 12)
  return {
    weekday: new Intl.DateTimeFormat(locale, { weekday: 'short', timeZone: 'UTC' }).format(at),
    date: new Intl.DateTimeFormat(locale, { day: 'numeric', month: 'numeric', timeZone: 'UTC' }).format(at),
  }
}

// How long ago, for "updated 3 h ago": the largest sensible unit.
export function agoParts(seconds: number): { value: number; unit: 'second' | 'minute' | 'hour' | 'day' } {
  const s = Math.max(0, seconds)
  if (s < 90) return { value: -Math.max(1, Math.round(s)), unit: 'second' }
  if (s < 5400) return { value: -Math.round(s / 60), unit: 'minute' }
  if (s < 129600) return { value: -Math.round(s / 3600), unit: 'hour' }
  return { value: -Math.round(s / 86400), unit: 'day' }
}
