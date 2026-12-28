import { describe, expect, it } from 'vitest'
import { parseClock, parseLength } from './timeInput'

describe('parseClock', () => {
  it('reads seconds, m:ss and h:mm:ss', () => {
    expect(parseClock('90')).toBe(90)
    expect(parseClock('1:30')).toBe(90)
    expect(parseClock('1:02:03')).toBe(3723)
  })
  it('refuses anything else', () => {
    for (const bad of ['', 'abc', '1:60', '1:2:3:4', '-1', '12:3x']) expect(parseClock(bad)).toBeNull()
  })
  it('parseLength falls back to 0', () => {
    expect(parseLength('43:20')).toBe(2600)
    expect(parseLength('??')).toBe(0)
  })
})
