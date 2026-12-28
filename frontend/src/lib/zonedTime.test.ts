import { describe, expect, it } from 'vitest'
import { dayKey, zonedUnix } from './zonedTime'

describe('zonedTime', () => {
  it('names the day in the display zone, not the browser zone', () => {
    const t = Date.UTC(2026, 9, 25, 23, 30) / 1000 // 23:30 UTC
    expect(dayKey(t, 'UTC')).toBe('2026-10-25')
    expect(dayKey(t, 'Europe/Berlin')).toBe('2026-10-26') // 00:30 CET
  })

  it('finds 20:00 in the zone across the DST change', () => {
    const before = zonedUnix('Europe/Berlin', 0, 20, 0, Date.UTC(2026, 9, 24, 12)) // CEST, UTC+2
    const after = zonedUnix('Europe/Berlin', 2, 20, 0, Date.UTC(2026, 9, 24, 12)) // CET, UTC+1
    expect(new Date(before * 1000).toISOString()).toBe('2026-10-24T18:00:00.000Z')
    expect(new Date(after * 1000).toISOString()).toBe('2026-10-26T19:00:00.000Z')
  })
})
