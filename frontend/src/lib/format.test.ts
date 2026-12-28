import { describe, expect, it } from 'vitest'
import { formatBoxSize, formatMoment } from './format'

const at = Date.UTC(2026, 9, 25, 18, 15) // 18:15 UTC

describe('formatMoment', () => {
  it('uses the language’s own hour cycle everywhere', () => {
    expect(formatMoment(at, 'time', 'en-US', 'UTC')).toMatch(/6:15\s?PM/)
    expect(formatMoment(at, 'time', 'de-DE', 'UTC')).toBe('18:15')
    // the same cycle in every kind that shows a time
    expect(formatMoment(at, 'weekdayTime', 'en-US', 'UTC')).toMatch(/PM/)
    expect(formatMoment(at, 'dateTime', 'en-US', 'UTC')).toMatch(/PM/)
    expect(formatMoment(at, 'dayTime', 'de-DE', 'UTC')).not.toMatch(/PM/)
  })

  it('reads the clock in the display zone', () => {
    expect(formatMoment(at, 'time', 'de-DE', 'Europe/Berlin')).toBe('19:15') // CET after the DST change
    expect(formatMoment(at, 'time', 'de-DE', 'Asia/Tokyo')).toBe('03:15')
  })

  it('accepts a Date as well as milliseconds', () => {
    expect(formatMoment(new Date(at), 'date', 'en-US', 'UTC')).toBe('Oct 25, 2026')
  })
})

// Intl puts a no-break space between number and unit.
const box = (text: string, locale: string) => formatBoxSize(text, locale).replace(/\u00a0/g, ' ')

describe('formatBoxSize', () => {
  it("formats the box's own size text per locale, in its own unit", () => {
    expect(box('263.947 GB', 'de-DE')).toBe('263,9 GB')
    expect(box('263.947 GB', 'en-US')).toBe('263.9 GB')
    expect(box('2 TB', 'de-DE')).toBe('2 TB')
    expect(box('1.5 TB', 'it-IT')).toBe('1,5 TB')
  })
  it('shows anything else as it came', () => {
    expect(box('unknown', 'de-DE')).toBe('unknown')
    expect(box('', 'de-DE')).toBe('')
  })
})
