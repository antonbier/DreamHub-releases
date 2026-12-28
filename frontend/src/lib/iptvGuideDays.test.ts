import { describe, expect, it } from 'vitest'
import { addDays, agoParts, dayKey, dayStrip, daysWithProgrammes, programmesOn } from './iptvGuideDays'

const at = (iso: string) => Date.parse(iso) / 1000

describe('guide days', () => {
  it('names a day in the display zone, not in UTC', () => {
    // 23:30 UTC on the 26th is already the 27th in Berlin (UTC+2 in October)
    expect(dayKey(at('2026-10-26T23:30:00Z'), 'Europe/Berlin')).toBe('2026-10-27')
    expect(dayKey(at('2026-10-26T23:30:00Z'), 'UTC')).toBe('2026-10-26')
  })

  it('counts days by the calendar, also over a clock change', () => {
    expect(addDays('2026-10-31', 1)).toBe('2026-11-01')
    expect(addDays('2026-12-31', 1)).toBe('2027-01-01')
    expect(addDays('2026-02-27', 2)).toBe('2026-03-01')
    // Europe changes its clock on 2026-10-25 (a 25-hour day): still seven different days
    const strip = dayStrip(at('2026-10-24T10:00:00Z'), 7, 'Europe/Berlin')
    expect(strip).toEqual(['2026-10-24', '2026-10-25', '2026-10-26', '2026-10-27', '2026-10-28', '2026-10-29', '2026-10-30'])
  })

  it('lists a day from the start of its programmes and keeps them in order', () => {
    const list = [
      { title: 'late', start: at('2026-10-27T23:30:00Z'), end: at('2026-10-28T00:30:00Z') },
      { title: 'early', start: at('2026-10-27T05:00:00Z'), end: at('2026-10-27T06:00:00Z') },
      { title: 'next day', start: at('2026-10-28T08:00:00Z'), end: at('2026-10-28T09:00:00Z') },
    ]
    expect(programmesOn(list, '2026-10-27', 'UTC').map((p) => p.title)).toEqual(['early', 'late'])
    // the same list in Berlin: "late" starts after midnight (UTC+1), so it belongs to the 28th
    expect(programmesOn(list, '2026-10-28', 'Europe/Berlin').map((p) => p.title)).toEqual(['late', 'next day'])
    expect([...daysWithProgrammes(list, 'UTC')].sort()).toEqual(['2026-10-27', '2026-10-28'])
  })

  it('picks the unit for "updated … ago"', () => {
    expect(agoParts(5)).toEqual({ value: -5, unit: 'second' })
    expect(agoParts(10 * 60)).toEqual({ value: -10, unit: 'minute' })
    expect(agoParts(3 * 3600)).toEqual({ value: -3, unit: 'hour' })
    expect(agoParts(3 * 86400)).toEqual({ value: -3, unit: 'day' })
    expect(agoParts(-4)).toEqual({ value: -1, unit: 'second' })
  })
})
